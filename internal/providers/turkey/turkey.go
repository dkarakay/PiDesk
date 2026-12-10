// Package turkey gathers the Türkiye page: dollar/euro → lira rates (with a
// month of history), Istanbul's weather, and the next public holidays.
package turkey

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"pidesk/internal/providers/weather"
)

var (
	RatesURL    = "https://api.frankfurter.dev/v1/"
	HolidaysURL = "https://date.nager.at/api/v3/NextPublicHolidays/TR"
)

type Turkey struct {
	Rates    *Rates           `json:"rates,omitempty"`
	Weather  *weather.Weather `json:"weather,omitempty"`
	Holidays []Holiday        `json:"holidays,omitempty"`
	Place    *Place           `json:"place,omitempty"` // a random place, with its photo
	Notes    []string         `json:"notes,omitempty"`
}

type Rates struct {
	Date    string    `json:"date"`
	USD     float64   `json:"usd"`     // lira per dollar
	EUR     float64   `json:"eur"`     // lira per euro
	EURUSD  float64   `json:"eurusd"`  // dollars per euro
	WeekAgo float64   `json:"weekAgo"` // lira per dollar a week earlier
	Month   []float64 `json:"month"`   // lira per dollar, last ~30 days (working days)
}

type Place struct {
	Name   string `json:"name"`
	Region string `json:"region,omitempty"`
	Photo  string `json:"photo"` // Wikimedia Commons, ~1200 px wide
	Link   string `json:"link"`  // its Wikidata page
}

type Holiday struct {
	Date      string `json:"date"`
	Name      string `json:"name"`      // Turkish
	English   string `json:"english"`   //
	Tentative bool   `json:"tentative"` // religious dates can move a day
}

type Provider struct {
	Every  time.Duration
	Client *http.Client
	Now    func() time.Time
	Dir    string // where the list of places is kept between restarts ("" = memory only)

	places   []Place // famous places in Türkiye (Wikidata), re-read daily
	placesAt time.Time
}

var SPARQLURL = "https://query.wikidata.org/sparql"

// Places in Türkiye with a photo: cities, ancient sites, mosques, castles,
// palaces, museums, parks, lakes, mountains, beaches, islands, sights…
const placesQuery = `SELECT DISTINCT ?item ?itemLabel ?img ?regionLabel WHERE {
  VALUES ?type { wd:Q515 wd:Q1549591 wd:Q839954 wd:Q15661340 wd:Q32815 wd:Q23413 wd:Q16560 wd:Q33506
    wd:Q46169 wd:Q23397 wd:Q8502 wd:Q40080 wd:Q23442 wd:Q570116 wd:Q16970 wd:Q12280 wd:Q35509 wd:Q34038
    wd:Q2065736 wd:Q1076486 wd:Q4022 wd:Q44782 wd:Q57821 wd:Q9259 wd:Q123705 }
  ?item wdt:P31 ?type; wdt:P17 wd:Q43; wdt:P18 ?img; wikibase:sitelinks ?n.
  FILTER(?n >= 12) FILTER(!REGEX(STR(?img), "(?i)\\.(svg|png|gif|tif)$"))
  OPTIONAL { ?item wdt:P131 ?region }
  SERVICE wikibase:label { bd:serviceParam wikibase:language "tr,en". }
}`

func (p *Provider) ID() string              { return "turkey" }
func (p *Provider) Interval() time.Duration { return p.Every }
func (p *Provider) Timeout() time.Duration  { return 3 * time.Minute } // Wikidata can be slow
func (p *Provider) CacheKey() string        { return "v6" }

func (p *Provider) Fetch(ctx context.Context) (any, error) {
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	var out Turkey
	if r, err := p.rates(ctx, now()); err != nil {
		out.Notes = append(out.Notes, "rates: "+err.Error())
	} else {
		out.Rates = r
	}
	wp := &weather.Provider{Lat: 41.0082, Lon: 28.9784, Timezone: "Europe/Istanbul", Imperial: false, Client: p.Client} // °C, as in Türkiye
	if w, err := wp.Fetch(ctx); err != nil {
		out.Notes = append(out.Notes, "weather: "+err.Error())
	} else if ww, ok := w.(weather.Weather); ok {
		out.Weather = &ww
	} else if ww, ok := w.(*weather.Weather); ok {
		out.Weather = ww
	}
	if h, err := p.holidays(ctx); err != nil {
		out.Notes = append(out.Notes, "holidays: "+err.Error())
	} else {
		out.Holidays = h
	}
	if pl, err := p.place(ctx, now()); err != nil {
		out.Notes = append(out.Notes, "photo: "+err.Error())
	} else {
		out.Place = pl
	}
	if out.Rates == nil && out.Weather == nil && out.Holidays == nil {
		return nil, errors.New(strings.Join(out.Notes, "; "))
	}
	return out, nil
}

func (p *Provider) get(ctx context.Context, url string, v any) error {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "PiDesk home display")
	resp, err := p.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(v)
}

func (p *Provider) rates(ctx context.Context, now time.Time) (*Rates, error) {
	from := now.AddDate(0, 0, -35).Format("2006-01-02")
	var ts struct {
		Rates map[string]map[string]float64 `json:"rates"`
	}
	if err := p.get(ctx, RatesURL+from+"..?from=USD&to=TRY,EUR", &ts); err != nil {
		return nil, err
	}
	days := make([]string, 0, len(ts.Rates))
	for d := range ts.Rates {
		days = append(days, d)
	}
	if len(days) == 0 {
		return nil, errors.New("no rates")
	}
	sort.Strings(days)
	r := &Rates{}
	for _, d := range days {
		r.Month = append(r.Month, ts.Rates[d]["TRY"])
	}
	last := ts.Rates[days[len(days)-1]]
	r.Date, r.USD = days[len(days)-1], last["TRY"]
	if last["EUR"] > 0 {
		r.EUR = last["TRY"] / last["EUR"]
		r.EURUSD = 1 / last["EUR"]
	}
	weekAgo := now.AddDate(0, 0, -7).Format("2006-01-02")
	for _, d := range days { // last rate on or before a week ago
		if d <= weekAgo {
			r.WeekAgo = ts.Rates[d]["TRY"]
		}
	}
	return r, nil
}

func (p *Provider) holidays(ctx context.Context) ([]Holiday, error) {
	var list []struct {
		Date      string `json:"date"`
		LocalName string `json:"localName"`
		Name      string `json:"name"`
	}
	if err := p.get(ctx, HolidaysURL, &list); err != nil {
		return nil, err
	}
	var out []Holiday
	for _, h := range list {
		tentative := strings.Contains(h.Name, "Tentative")
		clean := func(s string) string {
			s = strings.ReplaceAll(s, "(Tentative Date)", "")
			return strings.TrimSpace(s)
		}
		out = append(out, Holiday{Date: h.Date, Name: clean(h.LocalName), English: clean(h.Name), Tentative: tentative})
	}
	return out, nil
}

// place picks a random place (not the same as last time).
func (p *Provider) place(ctx context.Context, now time.Time) (*Place, error) {
	if len(p.places) == 0 && p.Dir != "" {
		if b, err := os.ReadFile(filepath.Join(p.Dir, "turkey-places.json")); err == nil {
			var saved struct {
				At     time.Time
				Places []Place
			}
			if json.Unmarshal(b, &saved) == nil {
				p.places, p.placesAt = saved.Places, saved.At
			}
		}
	}
	if len(p.places) == 0 || now.Sub(p.placesAt) > 7*24*time.Hour {
		u := SPARQLURL + "?query=" + url.QueryEscape(placesQuery)
		var res struct {
			Results struct {
				Bindings []map[string]struct {
					Value string `json:"value"`
				} `json:"bindings"`
			} `json:"results"`
		}
		req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/sparql-results+json")
		req.Header.Set("User-Agent", "PiDesk home display")
		resp, err := (&http.Client{Timeout: 100 * time.Second}).Do(req) // Wikidata can take a minute
		if err != nil {
			if len(p.places) == 0 {
				return nil, errors.New("cannot reach Wikidata")
			}
		} else {
			err = json.NewDecoder(resp.Body).Decode(&res)
			resp.Body.Close()
			if err == nil && resp.StatusCode == 200 {
				seen := map[string]bool{}
				var list []Place
				for _, b := range res.Results.Bindings {
					link := b["item"].Value
					if seen[link] {
						continue
					}
					seen[link] = true
					name := b["itemLabel"].Value
					if strings.HasPrefix(name, "Q") && strings.Trim(name[1:], "0123456789") == "" {
						continue // no Turkish or English name
					}
					photo := strings.Replace(b["img"].Value, "http://", "https://", 1) + "?width=1200"
					list = append(list, Place{Name: name, Region: b["regionLabel"].Value, Photo: photo, Link: link})
				}
				if len(list) > 0 {
					p.places, p.placesAt = list, now
					if p.Dir != "" {
						b, _ := json.Marshal(struct {
							At     time.Time
							Places []Place
						}{now, list})
						os.WriteFile(filepath.Join(p.Dir, "turkey-places.json"), b, 0o644)
					}
				}
			}
		}
	}
	if len(p.places) == 0 {
		return nil, errors.New("no places")
	}
	// One place a day: the same all day, a new one at midnight (Istanbul time).
	day := now
	if ist, err := time.LoadLocation("Europe/Istanbul"); err == nil {
		day = now.In(ist)
	}
	h := fnv.New32a()
	h.Write([]byte(day.Format("2006-01-02")))
	pl := p.places[int(h.Sum32()%uint32(len(p.places)))]
	return &pl, nil
}
