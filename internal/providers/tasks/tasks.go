// Package tasks reads open Google Tasks through the sheet's Apps Script
// (deploy/sheet-script.gs) and ticks them off.
package tasks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

type Tasks struct {
	Items []Task `json:"items"`
}

type Task struct {
	ID       string `json:"id"`
	List     string `json:"list"`
	ListName string `json:"listName,omitempty"`
	Title    string `json:"title"`
	Notes    string `json:"notes,omitempty"`
	Due      string `json:"due,omitempty"` // YYYY-MM-DD
}

type Provider struct {
	URL    string // the script's web app link (secret: never logged)
	Every  time.Duration
	Client *http.Client
}

func (p *Provider) ID() string              { return "tasks" }
func (p *Provider) Interval() time.Duration { return p.Every }
func (p *Provider) CacheKey() string        { return "v1" }

// errScript hides the link: errors end up on screen and in the log.
func errScript(format string, a ...any) error {
	return fmt.Errorf("tasks script: "+format, a...)
}

func (p *Provider) Fetch(ctx context.Context) (any, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", p.URL+"?action=tasks", nil)
	if err != nil {
		return nil, errScript("bad link")
	}
	resp, err := p.Client.Do(req)
	if err != nil {
		return nil, errScript("unreachable")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode != 200 {
		return nil, errScript("HTTP %d", resp.StatusCode)
	}
	var out struct {
		Tasks *[]Task `json:"tasks"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, errScript("%s", why(body))
	}
	if out.Tasks == nil {
		return nil, errScript("no task list (update the script and deploy a new version)")
	}
	items := *out.Tasks
	Sort(items)
	return Tasks{Items: items}, nil
}

// Sort: dated tasks first, soonest (and overdue) first; then the rest in
// the order Google Tasks has them.
func Sort(items []Task) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i].Due, items[j].Due
		if (a == "") != (b == "") {
			return a != ""
		}
		return a < b
	})
}

// Done marks a task completed.
func (p *Provider) Done(ctx context.Context, list, id string) error {
	if list == "" || id == "" {
		return errors.New("missing task")
	}
	b, _ := json.Marshal(map[string]string{"action": "taskDone", "list": list, "id": id})
	req, err := http.NewRequestWithContext(ctx, "POST", p.URL, bytes.NewReader(b))
	if err != nil {
		return errScript("bad link")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.Client.Do(req)
	if err != nil {
		return errScript("unreachable")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	var r struct {
		OK bool `json:"ok"`
	}
	if resp.StatusCode != 200 || json.Unmarshal(body, &r) != nil || !r.OK {
		return errScript("could not complete the task (HTTP %d)", resp.StatusCode)
	}
	return nil
}

// why explains a non-JSON answer from Google (an error page), in words.
func why(body []byte) string {
	t := strings.ToLower(string(body))
	switch {
	case strings.Contains(t, "function not found: doget"), strings.Contains(t, "script function not found"):
		return "the live version is still the old script (Deploy → Manage deployments → ✎ → New version)"
	case strings.Contains(t, "authorization is required"), strings.Contains(t, "you do not have permission"), strings.Contains(t, "requires authorization"):
		return "the script needs your permission (run it once in the editor and allow access)"
	case strings.Contains(t, "tasks is not defined"):
		return "the Google Tasks API service is not added (Services + → Google Tasks API)"
	case strings.Contains(t, "accounts.google.com"), strings.Contains(t, "sign in"):
		return "Google asks to sign in: set Who has access to \"Anyone\""
	}
	// Google's error pages carry the message in a <div> near the top.
	if i := strings.Index(t, "<title>"); i >= 0 {
		if j := strings.Index(t[i:], "</title>"); j > 0 {
			return "not JSON: " + strings.TrimSpace(string(body[i+7:i+j]))
		}
	}
	return "not JSON"
}
