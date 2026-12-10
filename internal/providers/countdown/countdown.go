// Package countdown reads the sheet's "Countdowns" tab: Event | Date | Every year.
package countdown

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"pidesk/internal/sheet"
)

type Countdowns struct {
	Items []Item `json:"items"`
}

type Item struct {
	Name string `json:"name"`
	Date string `json:"date"` // YYYY-MM-DD, the next time it happens
}

type Provider struct {
	Sheet    string
	Client   *http.Client
	Every    time.Duration
	Location *time.Location
}

func (p *Provider) ID() string              { return "countdown" }
func (p *Provider) Interval() time.Duration { return p.Every }
func (p *Provider) CacheKey() string        { return "v1" }

var layouts = []string{"2006-01-02", "1/2/2006", "01/02/2006", "2.1.2006", "02.01.2006", "January 2, 2006", "Jan 2, 2006",
	"2 January 2006", "2 Jan 2006", "1/2/2006 15:04:05", "2006-01-02 15:04:05"}

func parseDate(s string, loc *time.Location) (time.Time, bool) {
	s = strings.TrimSpace(s)
	for _, l := range layouts {
		if t, err := time.ParseInLocation(l, s, loc); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

// FromRows turns the tab's rows into upcoming countdowns, soonest first.
func FromRows(rows [][]string, today time.Time) ([]Item, error) {
	if len(rows) == 0 || len(rows[0]) < 2 || !strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(rows[0][0], "\ufeff")), "event") {
		return nil, errors.New(`the Countdowns tab needs the headers "Event" and "Date" in row 1`)
	}
	day := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, today.Location())
	var out []Item
	for _, r := range rows[1:] {
		if len(r) < 2 || strings.TrimSpace(r[0]) == "" {
			continue
		}
		t, ok := parseDate(r[1], today.Location())
		if !ok {
			continue
		}
		yearly := len(r) > 2 && strings.TrimSpace(r[2]) != "" && !strings.EqualFold(strings.TrimSpace(r[2]), "no")
		if yearly {
			t = time.Date(day.Year(), t.Month(), t.Day(), 0, 0, 0, 0, day.Location())
			if t.Before(day) {
				t = t.AddDate(1, 0, 0)
			}
		}
		if t.Before(day) {
			continue
		}
		out = append(out, Item{Name: strings.TrimSpace(r[0]), Date: t.Format("2006-01-02")})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Date < out[j].Date })
	return out, nil
}

func (p *Provider) Fetch(ctx context.Context) (any, error) {
	rows, err := sheet.Read(ctx, p.Client, p.Sheet, "Countdowns")
	if err != nil {
		return nil, err
	}
	items, err := FromRows(rows, time.Now().In(p.Location))
	if err != nil {
		items = nil // no "Countdowns" tab (yet): nothing to count down to
	}
	if items == nil {
		items = []Item{}
	}
	return Countdowns{Items: items}, nil
}
