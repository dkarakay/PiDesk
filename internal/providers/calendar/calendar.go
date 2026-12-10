// Package calendar reads calendars from iCal (.ics) links, such as Google
// Calendar's "secret address in iCal format", and returns upcoming events.
package calendar

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/apognu/gocal"
)

type Source struct {
	Name  string
	URL   string
	Color string
}

type Provider struct {
	Sources   []Source
	Location  *time.Location // the display's time zone
	DaysAhead int
	Every     time.Duration
	Client    *http.Client
	Now       func() time.Time // for tests
}

func (p *Provider) ID() string { return "calendar" }

// CacheKey changes whenever the set of calendars (or the window) changes, so
// a cached agenda from the old settings is not shown after a restart. It is a
// hash: the secret URLs never reach the cache file.
func (p *Provider) CacheKey() string {
	h := sha256.New()
	fmt.Fprintf(h, "days=%d\n", p.DaysAhead)
	for _, s := range p.Sources {
		fmt.Fprintf(h, "%s\x00%s\x00%s\n", s.Name, s.URL, s.Color)
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
}
func (p *Provider) Interval() time.Duration { return p.Every }

// Agenda is the payload sent to the screen.
type Agenda struct {
	Events   []Event  `json:"events"`
	Failed   []string `json:"failed,omitempty"` // calendar names that could not be fetched
	Calendar []string `json:"calendars"`
}

type Event struct {
	Title    string `json:"title"`
	Start    int64  `json:"start"` // unix seconds
	End      int64  `json:"end"`
	AllDay   bool   `json:"allDay"`
	Day      string `json:"day"`    // YYYY-MM-DD in the display's time zone (first day)
	EndDay   string `json:"endDay"` // last day it covers (inclusive)
	Location string `json:"location,omitempty"`
	Calendar string `json:"calendar"`
	Color    string `json:"color,omitempty"`
}

// maxBytes guards against a runaway download filling the Pi's memory.
const maxBytes = 8 << 20

func (p *Provider) Fetch(ctx context.Context) (any, error) {
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	loc := p.Location
	if loc == nil {
		loc = time.Local
	}
	t := now().In(loc)
	from := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc) // start of today
	to := from.AddDate(0, 0, p.DaysAhead)

	out := &Agenda{Events: []Event{}}
	var errs []error
	for _, src := range p.Sources {
		out.Calendar = append(out.Calendar, src.Name)
		evs, err := p.fetchOne(ctx, src, from, to, loc)
		if err != nil {
			// Never put the URL in errors: it is a secret.
			errs = append(errs, fmt.Errorf("%s: %w", src.Name, err))
			out.Failed = append(out.Failed, src.Name)
			continue
		}
		out.Events = append(out.Events, evs...)
	}
	if len(p.Sources) > 0 && len(errs) == len(p.Sources) {
		return nil, errors.Join(errs...) // all failed: keep the cached agenda instead
	}

	sort.SliceStable(out.Events, func(i, j int) bool {
		a, b := out.Events[i], out.Events[j]
		if a.Day != b.Day {
			return a.Day < b.Day
		}
		if a.AllDay != b.AllDay {
			return a.AllDay // all-day events first within a day
		}
		if a.Start != b.Start {
			return a.Start < b.Start
		}
		return a.Title < b.Title
	})
	return out, nil
}

func (p *Provider) fetchOne(ctx context.Context, src Source, from, to time.Time, loc *time.Location) ([]Event, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.URL, nil)
	if err != nil {
		return nil, errors.New("invalid url")
	}
	req.Header.Set("User-Agent", "PiDesk/0.1")
	client := p.Client
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		var ue interface{ Unwrap() error }
		if errors.As(err, &ue) {
			err = ue.Unwrap() // drop the *url.Error wrapper, which contains the URL
		}
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxBytes))
	if err != nil {
		return nil, err
	}
	return Parse(body, src, from, to, loc)
}

// Parse expands the events of one iCal document that overlap [from, to).
func Parse(ics []byte, src Source, from, to time.Time, loc *time.Location) ([]Event, error) {
	c := gocal.NewParser(bytes.NewReader(ics))
	c.Start, c.End = &from, &to
	c.SkipBounds = false
	// Lenient: an event with a minor defect (e.g. no DTSTAMP) is kept rather
	// than failing the whole calendar.
	c.Strict.Mode = gocal.StrictModeFailAttribute
	if err := c.Parse(); err != nil {
		return nil, fmt.Errorf("parse: %w", err)
	}

	var out []Event
	for _, e := range c.Events {
		if e.Start == nil || strings.EqualFold(e.Status, "CANCELLED") {
			continue
		}
		start, end := *e.Start, *e.Start
		if e.End != nil {
			end = *e.End
		}
		allDay := isAllDay(e)

		var day, endDay string
		if allDay {
			// All-day dates are floating calendar dates: don't shift them by
			// time zone. gocal already turns the exclusive DTEND date into
			// the last instant of the final day (23:59:59.999 UTC).
			day = start.Format("2006-01-02")
			last := end
			if last.Before(start) {
				last = start
			}
			endDay = last.Format("2006-01-02")
		} else {
			day = start.In(loc).Format("2006-01-02")
			last := end.Add(-time.Second)
			if last.Before(start) {
				last = start
			}
			endDay = last.In(loc).Format("2006-01-02")
		}

		out = append(out, Event{
			Title:    cleanText(e.Summary, "(no title)"),
			Start:    start.Unix(),
			End:      end.Unix(),
			AllDay:   allDay,
			Day:      day,
			EndDay:   endDay,
			Location: cleanText(e.Location, ""),
			Calendar: src.Name,
			Color:    src.Color,
		})
	}
	return out, nil
}

func isAllDay(e gocal.Event) bool {
	if p := e.RawStart.Params; p != nil {
		if v, ok := p["VALUE"]; ok && strings.EqualFold(v, "DATE") {
			return true
		}
	}
	return len(e.RawStart.Value) == 8 // YYYYMMDD
}

func cleanText(s, empty string) string {
	s = strings.TrimSpace(strings.NewReplacer(`\,`, ",", `\;`, ";", `\n`, " ", `\N`, " ", "\r", "", "\n", " ").Replace(s))
	if s == "" {
		return empty
	}
	return s
}
