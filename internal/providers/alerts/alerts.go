// Package alerts reads the US National Weather Service's active alerts
// (warnings, watches, advisories) for the display's location.
package alerts

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"time"
)

var BaseURL = "https://api.weather.gov/alerts/active"

type Alerts struct {
	Items []Alert `json:"items"`
}

type Alert struct {
	Event       string `json:"event"`    // "Winter Storm Warning"
	Severity    string `json:"severity"` // Extreme, Severe, Moderate, Minor, Unknown
	Headline    string `json:"headline"`
	Description string `json:"description"`
	Ends        int64  `json:"ends,omitempty"` // unix seconds
}

type Provider struct {
	Lat, Lon float64
	Every    time.Duration
	Client   *http.Client
}

func (p *Provider) ID() string              { return "alerts" }
func (p *Provider) Interval() time.Duration { return p.Every }
func (p *Provider) CacheKey() string        { return fmt.Sprintf("v1|%.3f,%.3f", p.Lat, p.Lon) }

var rank = map[string]int{"Extreme": 0, "Severe": 1, "Moderate": 2, "Minor": 3}

func (p *Provider) Fetch(ctx context.Context) (any, error) {
	u := fmt.Sprintf("%s?point=%.4f,%.4f&status=actual", BaseURL, p.Lat, p.Lon)
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "PiDesk home display")
	req.Header.Set("Accept", "application/geo+json")
	resp, err := p.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 400 || resp.StatusCode == 404 {
		return Alerts{Items: []Alert{}}, nil // outside the US: the NWS has nothing to say
	}
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("weather.gov: HTTP %d", resp.StatusCode)
	}
	var body struct {
		Features []struct {
			Properties struct {
				Event       string `json:"event"`
				Severity    string `json:"severity"`
				Headline    string `json:"headline"`
				Description string `json:"description"`
				Ends        string `json:"ends"`
				Expires     string `json:"expires"`
			} `json:"properties"`
		} `json:"features"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	out := Alerts{Items: []Alert{}}
	seen := map[string]bool{}
	for _, f := range body.Features {
		pr := f.Properties
		if pr.Event == "" || seen[pr.Event] {
			continue // the same alert is often issued by several offices/zones
		}
		seen[pr.Event] = true
		a := Alert{Event: pr.Event, Severity: pr.Severity, Headline: pr.Headline, Description: pr.Description}
		end := pr.Ends
		if end == "" {
			end = pr.Expires
		}
		if t, err := time.Parse(time.RFC3339, end); err == nil {
			a.Ends = t.Unix()
		}
		out.Items = append(out.Items, a)
	}
	sort.SliceStable(out.Items, func(i, j int) bool {
		ri, ok := rank[out.Items[i].Severity]
		if !ok {
			ri = 4
		}
		rj, ok := rank[out.Items[j].Severity]
		if !ok {
			rj = 4
		}
		return ri < rj
	})
	return out, nil
}
