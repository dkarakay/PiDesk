// Package health watches the Pi itself (temperature, power, disk) and the
// other data sources, and reports problems worth a small note on screen.
package health

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"pidesk/internal/hub"
)

type Health struct {
	Problems []Problem `json:"problems"`
	TempC    float64   `json:"tempC,omitempty"`
}

type Problem struct {
	Level string `json:"level"` // "warn" or "bad"
	Text  string `json:"text"`
}

type Provider struct {
	Every    time.Duration
	Disk     string                         // path on the disk to watch ("/")
	Sources  func() map[string]hub.Envelope // the other providers' latest results
	Names    map[string]string              // provider id → name on screen
	Location *time.Location
	lowPower int // checks in a row with under-voltage right now
}

func (p *Provider) ID() string              { return "health" }
func (p *Provider) Interval() time.Duration { return p.Every }
func (p *Provider) CacheKey() string        { return "v1" }

func (p *Provider) Fetch(ctx context.Context) (any, error) {
	h := Health{Problems: []Problem{}}
	if b, err := os.ReadFile("/sys/class/thermal/thermal_zone0/temp"); err == nil {
		if m, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
			h.TempC = float64(m) / 1000
			switch {
			case h.TempC >= 80:
				h.Problems = append(h.Problems, Problem{"bad", fmt.Sprintf("Pi is very hot: %.0f °C", h.TempC)})
			case h.TempC >= 72:
				h.Problems = append(h.Problems, Problem{"warn", fmt.Sprintf("Pi is warm: %.0f °C", h.TempC)})
			}
		}
	}
	// Power: only what is happening now (the "has happened since boot" bits
	// stay set for good on this Pi's weak supply), and only when it lasts.
	if out, err := exec.CommandContext(ctx, "vcgencmd", "get_throttled").Output(); err == nil {
		s := strings.TrimPrefix(strings.TrimSpace(string(out)), "throttled=")
		if v, err := strconv.ParseUint(strings.TrimPrefix(s, "0x"), 16, 32); err == nil {
			if v&0x1 != 0 {
				p.lowPower++
			} else {
				p.lowPower = 0
			}
			if p.lowPower >= 3 {
				h.Problems = append(h.Problems, Problem{"warn", "Power supply too weak right now"})
			}
			// 0x8: too warm. 0x4 alone: slowed down, here nearly always for low power.
			if v&0x8 != 0 {
				h.Problems = append(h.Problems, Problem{"warn", "Pi is slowing down to cool off"})
			} else if v&0x4 != 0 && p.lowPower < 3 && v&0x1 != 0 {
				h.Problems = append(h.Problems, Problem{"warn", "Pi is slowing down: power supply too weak"})
			}
		}
	}
	if p.Disk != "" {
		var st syscall.Statfs_t
		if syscall.Statfs(p.Disk, &st) == nil && st.Blocks > 0 {
			free := float64(st.Bavail) / float64(st.Blocks)
			if free < 0.08 {
				h.Problems = append(h.Problems, Problem{"bad", fmt.Sprintf("Disk almost full: %.0f%% free", free*100)})
			}
		}
	}
	if p.Sources != nil {
		var ids []string
		snap := p.Sources()
		for id := range snap {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			env := snap[id]
			name, ok := p.Names[id]
			if !ok || env.Error == "" {
				continue
			}
			if env.FetchedAt.IsZero() {
				h.Problems = append(h.Problems, Problem{"warn", name + " isn't loading"})
			} else if since := time.Since(env.FetchedAt); since > 3*time.Hour {
				h.Problems = append(h.Problems, Problem{"warn", fmt.Sprintf("%s not updated since %s", name, when(env.FetchedAt.In(p.Location)))})
			}
		}
	}
	return h, nil
}

func when(t time.Time) string {
	if time.Since(t) < 20*time.Hour {
		return t.Format("15:04")
	}
	return t.Format("Mon 15:04")
}
