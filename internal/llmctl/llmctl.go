// Package llmctl lets the ⋯ menu start and stop the local LLM on the PC.
// The PC is never contacted directly: a small helper on the PC asks the Pi
// every few seconds whether there is something to do (start / stop) and
// reports the LLM's state with each ask. Only a helper with the token (a
// file in the state folder, copied to the PC once) can do that.
package llmctl

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// States the helper reports.
const (
	Off      = "off"
	Starting = "starting"
	Ready    = "ready"
	Stopping = "stopping"
)

// A start may take this long (Windows waking, the model loading) before it
// counts as failed.
const giveUp = 10 * time.Minute

// The helper counts as connected when it asked within this time.
const helperGone = 30 * time.Second

type Ctl struct {
	token string
	now   func() time.Time

	mu        sync.Mutex
	want      string // "start", "stop" or ""
	id        int    // bumped with every new request
	delivered int    // the last id handed to the helper
	asked     time.Time
	state     string // as last reported by the helper
	seen      time.Time
	failed    string
}

// New loads the token from dir/llm.token, creating it the first time.
func New(dir string) (*Ctl, error) {
	if dir == "" {
		return nil, errors.New("llm: no state folder")
	}
	path := filepath.Join(dir, "llm.token")
	b, err := os.ReadFile(path)
	tok := strings.TrimSpace(string(b))
	if err != nil || len(tok) < 32 {
		raw := make([]byte, 24)
		if _, err := rand.Read(raw); err != nil {
			return nil, err
		}
		tok = hex.EncodeToString(raw)
		if err := os.WriteFile(path, []byte(tok+"\n"), 0o600); err != nil {
			return nil, err
		}
	}
	return &Ctl{token: tok, now: time.Now, state: Off}, nil
}

// Authorized checks the helper's token.
func (c *Ctl) Authorized(tok string) bool {
	return tok != "" && subtle.ConstantTimeCompare([]byte(tok), []byte(c.token)) == 1
}

// Request asks for "start" or "stop".
func (c *Ctl) Request(cmd string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.want, c.asked, c.failed = cmd, c.now(), ""
	c.id++
}

// Next is the helper's poll: it reports the LLM's state and gets the
// command to run, if any (each command is handed out once).
func (c *Ctl) Next(state string) (id int, cmd string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch state {
	case Off, Starting, Ready, Stopping:
		c.state = state
	}
	c.seen = c.now()
	c.settle()
	if c.want != "" && c.delivered != c.id {
		c.delivered = c.id
		return c.id, c.want
	}
	return 0, ""
}

// settle: a request is done when the reported state matches it.
func (c *Ctl) settle() {
	switch {
	case c.want == "start" && c.state == Ready, c.want == "stop" && c.state == Off:
		c.want = ""
	case c.want != "" && c.now().Sub(c.asked) > giveUp:
		if c.want == "start" {
			c.failed = "Could not start the LLM"
		} else {
			c.failed = "Could not stop the LLM"
		}
		c.want = ""
	}
}

// Status is what the ⋯ menu shows.
type Status struct {
	State  string `json:"state"`           // off, waking, starting, ready, stopping
	Helper bool   `json:"helper"`          // the PC helper is answering
	Error  string `json:"error,omitempty"` // the last request failed
	Since  int64  `json:"since,omitempty"` // when the pending request was made
}

func (c *Ctl) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.settle()
	helper := !c.seen.IsZero() && c.now().Sub(c.seen) < helperGone
	st := Status{State: c.state, Helper: helper, Error: c.failed}
	if !helper {
		st.State = Off // PC asleep or off: nothing is running
	}
	switch c.want {
	case "start":
		st.Since = c.asked.Unix()
		if !helper {
			st.State = "waking"
		} else if st.State != Ready {
			st.State = Starting
		}
	case "stop":
		st.Since = c.asked.Unix()
		if helper && st.State != Off {
			st.State = Stopping
		}
	}
	return st
}
