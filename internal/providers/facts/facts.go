// Package facts picks a few things worth knowing for the facts screen:
//   - On this day: a historical event for today's date (Wikipedia feed)
//   - A country: flag, capital, population… (Wikidata) + Wikipedia summary
//   - A US state: capital, nickname, statehood… (Wikidata) + Wikipedia summary
//   - Optionally a "did you know" fact from Gemini, on a rotating topic.
//
// Everything except Gemini is free and keyless. A new set is chosen at every
// refresh; one source failing does not hide the others.
package facts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"pidesk/internal/history"
)

const userAgent = "PiDesk/1.0 (personal wall display)"

type Facts struct {
	Date      string   `json:"date"` // YYYY-MM-DD, local
	OnThisDay *Event   `json:"onThisDay,omitempty"`
	Country   *Place   `json:"country,omitempty"`
	State     *Place   `json:"state,omitempty"`
	AI        *AIFact  `json:"ai,omitempty"`
	Notes     []string `json:"notes,omitempty"` // what failed (no links or keys)
}

type Event struct {
	Year  int    `json:"year"`
	Text  string `json:"text"`
	Title string `json:"title,omitempty"`
	Image string `json:"image,omitempty"`
}

type Place struct {
	Name       string  `json:"name"`
	Capital    string  `json:"capital,omitempty"`
	Population int64   `json:"population,omitempty"`
	AreaKm2    float64 `json:"areaKm2,omitempty"`
	Continent  string  `json:"continent,omitempty"`
	Languages  string  `json:"languages,omitempty"`
	Currency   string  `json:"currency,omitempty"`
	Nickname   string  `json:"nickname,omitempty"`
	Admitted   int     `json:"admitted,omitempty"` // year a US state joined
	Flag       string  `json:"flag,omitempty"`     // image URL
	Map        string  `json:"map,omitempty"`      // where it is: on the globe / in the US
	Image      string  `json:"image,omitempty"`    // Wikipedia thumbnail
	Summary    string  `json:"summary,omitempty"`
	Fact       string  `json:"fact,omitempty"` // one interesting fact (Gemini)
}

type AIFact struct {
	Topic string `json:"topic"`
	Title string `json:"title"`
	Text  string `json:"text"`
}

type Provider struct {
	Every    time.Duration
	Client   *http.Client
	Location *time.Location
	Gemini   *Gemini // nil = no AI fact
	Now      func() time.Time
	History  *history.Log
	Prev     func() (json.RawMessage, bool) // the last facts (cache), so a restart doesn't ask again

	last      *Facts
	mu        sync.Mutex
	countries []row
	states    []row
	listsAt   time.Time
	recent    []string // recent picks, to avoid repeats
}

func (p *Provider) ID() string              { return "facts" }
func (p *Provider) Interval() time.Duration { return 30 * time.Minute } // cheap check: new facts once a day
func (p *Provider) Timeout() time.Duration  { return 4 * time.Minute }  // Gemini can be slow
func (p *Provider) CacheKey() string        { return fmt.Sprintf("v3|ai=%v", p.Gemini != nil) }

func (p *Provider) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Provider) Fetch(ctx context.Context) (any, error) {
	now := p.now().In(p.Location)
	today := now.Format("2006-01-02")
	if p.last == nil && p.Prev != nil {
		if raw, ok := p.Prev(); ok {
			var f Facts
			if json.Unmarshal(raw, &f) == nil && f.Date != "" {
				p.last = &f
			}
		}
	}
	// One set of facts a day: refreshes and restarts show the same ones.
	// Only a Gemini part that failed earlier (quota) is tried again.
	if l := p.last; l != nil && l.Date == today && (l.Country == nil || l.State == nil) {
		if err := p.loadLists(ctx); err == nil {
			out := *l
			if out.Country == nil {
				out.Country, _ = p.pickPlace(ctx, p.countries, true)
			}
			if out.State == nil {
				out.State, _ = p.pickPlace(ctx, p.states, false)
			}
			var notes []string // drop the old "places" failure
			for _, n := range out.Notes {
				if !strings.HasPrefix(n, "places") {
					notes = append(notes, n)
				}
			}
			out.Notes = notes
			p.last = &out
		}
	}
	if l := p.last; l != nil && l.Date == today {
		if l.AI != nil || p.Gemini == nil {
			return *l, nil
		}
		f, err := p.Gemini.Fact(ctx, p.avoid())
		if err != nil {
			return *l, nil
		}
		out := *l
		out.AI = f
		p.remember(f.Title)
		if out.State != nil && out.State.Fact == "" {
			if s, err := p.Gemini.PlaceFact(ctx, "the US state of "+out.State.Name); err == nil {
				st := *out.State
				st.Fact = s
				out.State = &st
			}
		}
		p.last = &out
		return out, nil
	}
	out := Facts{Date: today}
	note := func(what string, err error) { out.Notes = append(out.Notes, what+": "+err.Error()) }

	if ev, err := p.onThisDay(ctx, now); err != nil {
		note("on this day", err)
	} else {
		out.OnThisDay = ev
	}
	if err := p.loadLists(ctx); err != nil {
		note("places", err)
	} else {
		if c, err := p.pickPlace(ctx, p.countries, true); err != nil {
			note("country", err)
		} else {
			out.Country = c
		}
		if s, err := p.pickPlace(ctx, p.states, false); err != nil {
			note("state", err)
		} else {
			out.State = s
		}
	}
	if p.Gemini != nil {
		if f, err := p.Gemini.Fact(ctx, p.avoid()); err != nil {
			note("gemini", err)
		} else {
			out.AI = f
			p.remember(f.Title)
		}
		if out.State != nil {
			if s, err := p.Gemini.PlaceFact(ctx, "the US state of "+out.State.Name); err == nil {
				out.State.Fact = s
			}
		}
	}
	if out.OnThisDay == nil && out.Country == nil && out.State == nil && out.AI == nil {
		return nil, errors.New(strings.Join(out.Notes, "; "))
	}
	p.log(now, out)
	p.last = &out
	return out, nil
}

// log writes what was picked to the history CSV.
func (p *Provider) log(now time.Time, f Facts) {
	if e := f.OnThisDay; e != nil {
		p.History.Add(now, "on this day", strconv.Itoa(e.Year), e.Title, e.Text)
	}
	if c := f.Country; c != nil {
		p.History.Add(now, "country", c.Continent, c.Name,
			fmt.Sprintf("Capital %s; population %d; languages %s; currency %s. %s", c.Capital, c.Population, c.Languages, c.Currency, c.Summary))
	}
	if s := f.State; s != nil {
		p.History.Add(now, "us state", s.Nickname, s.Name,
			fmt.Sprintf("Capital %s; statehood %d; population %d. %s %s", s.Capital, s.Admitted, s.Population, s.Fact, s.Summary))
	}
	if a := f.AI; a != nil {
		p.History.Add(now, "did you know", a.Topic, a.Title, a.Text)
	}
}

func (p *Provider) remember(s string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.recent = append(p.recent, s)
	if len(p.recent) > 40 {
		p.recent = p.recent[len(p.recent)-40:]
	}
}

func (p *Provider) avoid() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.recent...)
}

func (p *Provider) seen(s string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, r := range p.recent {
		if r == s {
			return true
		}
	}
	return false
}

// ------------------------------------------------------------- http utils --

func (p *Provider) getJSON(ctx context.Context, u string, hdr map[string]string, v any) error {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	for k, x := range hdr {
		req.Header.Set(k, x)
	}
	resp, err := p.Client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(v)
}

// ------------------------------------------------------------ on this day --

var OnThisDayURL = "https://api.wikimedia.org/feed/v1/wikipedia/en/onthisday/selected/%02d/%02d"

func (p *Provider) onThisDay(ctx context.Context, now time.Time) (*Event, error) {
	var feed struct {
		Selected []struct {
			Text  string `json:"text"`
			Year  int    `json:"year"`
			Pages []struct {
				Titles struct {
					Normalized string `json:"normalized"`
				} `json:"titles"`
				Thumbnail *struct {
					Source string `json:"source"`
				} `json:"thumbnail"`
			} `json:"pages"`
		} `json:"selected"`
	}
	if err := p.getJSON(ctx, fmt.Sprintf(OnThisDayURL, int(now.Month()), now.Day()), nil, &feed); err != nil {
		return nil, err
	}
	if len(feed.Selected) == 0 {
		return nil, errors.New("no events")
	}
	order := rand.Perm(len(feed.Selected))
	pick := feed.Selected[order[0]]
	for _, i := range order { // prefer one not shown recently
		if !p.seen(feed.Selected[i].Text) {
			pick = feed.Selected[i]
			break
		}
	}
	p.remember(pick.Text)
	ev := &Event{Year: pick.Year, Text: strings.TrimSpace(pick.Text)}
	for _, pg := range pick.Pages {
		if pg.Thumbnail != nil {
			ev.Title, ev.Image = pg.Titles.Normalized, pg.Thumbnail.Source
			break
		}
	}
	return ev, nil
}

// ------------------------------------------------------------------ places --

var SPARQLURL = "https://query.wikidata.org/sparql"

type row struct {
	Name, Capital, Continent, Languages, Currency, ISO, Nickname, Article, Maps string
	Population                                                                  int64
	Area                                                                        float64
	Admitted                                                                    int
}

const countriesQuery = `SELECT ?c ?name ?capital ?pop ?area ?iso ?continent ?article
  (GROUP_CONCAT(DISTINCT ?lang; separator=", ") AS ?langs) (SAMPLE(?cur) AS ?currency)
  (GROUP_CONCAT(DISTINCT ?map; separator="|") AS ?maps) WHERE {
  ?c wdt:P31 wd:Q3624078; wdt:P297 ?iso.
  FILTER NOT EXISTS { ?c wdt:P576 [] }
  ?c rdfs:label ?name. FILTER(LANG(?name)="en")
  OPTIONAL { ?c wdt:P36 ?cap. ?cap rdfs:label ?capital. FILTER(LANG(?capital)="en") }
  OPTIONAL { ?c wdt:P1082 ?pop }
  OPTIONAL { ?c wdt:P2046 ?area }
  OPTIONAL { ?c wdt:P30 ?ct. ?ct rdfs:label ?continent. FILTER(LANG(?continent)="en") }
  OPTIONAL { ?c wdt:P37 ?l. ?l rdfs:label ?lang. FILTER(LANG(?lang)="en") }
  OPTIONAL { ?c wdt:P38 ?cu. ?cu rdfs:label ?cur. FILTER(LANG(?cur)="en") }
  OPTIONAL { ?c wdt:P242 ?map }
  OPTIONAL { ?article schema:about ?c; schema:isPartOf <https://en.wikipedia.org/>. }
} GROUP BY ?c ?name ?capital ?pop ?area ?iso ?continent ?article`

const statesQuery = `SELECT ?c ?name ?capital ?pop ?admitted ?article
  (GROUP_CONCAT(DISTINCT ?nick; separator="|") AS ?nicks) (GROUP_CONCAT(DISTINCT ?map; separator="|") AS ?maps) WHERE {
  ?c wdt:P31 wd:Q35657.
  ?c rdfs:label ?name. FILTER(LANG(?name)="en")
  OPTIONAL { ?c wdt:P36 ?cap. ?cap rdfs:label ?capital. FILTER(LANG(?capital)="en") }
  OPTIONAL { ?c wdt:P1082 ?pop }
  OPTIONAL { ?c wdt:P571 ?admitted }
  OPTIONAL { ?c wdt:P1449 ?nick. FILTER(LANG(?nick)="en") }
  OPTIONAL { ?c wdt:P242 ?map }
  OPTIONAL { ?article schema:about ?c; schema:isPartOf <https://en.wikipedia.org/>. }
} GROUP BY ?c ?name ?capital ?pop ?admitted ?article`

// loadLists fetches the country and state tables about once a week.
func (p *Provider) loadLists(ctx context.Context) error {
	p.mu.Lock()
	fresh := len(p.countries) > 0 && len(p.states) > 0 && time.Since(p.listsAt) < 7*24*time.Hour
	p.mu.Unlock()
	if fresh {
		return nil
	}
	countries, err := p.query(ctx, countriesQuery)
	if err != nil {
		return fmt.Errorf("countries: %w", err)
	}
	states, err := p.query(ctx, statesQuery)
	if err != nil {
		return fmt.Errorf("states: %w", err)
	}
	if len(countries) < 100 || len(states) < 40 {
		return fmt.Errorf("unexpected list sizes %d/%d", len(countries), len(states))
	}
	p.mu.Lock()
	p.countries, p.states, p.listsAt = countries, states, time.Now()
	p.mu.Unlock()
	return nil
}

func (p *Provider) query(ctx context.Context, q string) ([]row, error) {
	var res struct {
		Results struct {
			Bindings []map[string]struct {
				Value string `json:"value"`
			} `json:"bindings"`
		} `json:"results"`
	}
	u := SPARQLURL + "?query=" + url.QueryEscape(q)
	// The full country list can take Wikidata well over 20 s to build.
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	c := *p.Client
	c.Timeout = 0
	if err := (&Provider{Client: &c}).getJSON(ctx, u, map[string]string{"Accept": "application/sparql-results+json"}, &res); err != nil {
		return nil, err
	}
	return parseRows(res.Results.Bindings), nil
}

// parseRows merges duplicate rows (several "best" values for one property)
// into one per item, keeping the largest population/area and earliest date.
func parseRows(bindings []map[string]struct {
	Value string `json:"value"`
}) []row {
	byItem := map[string]*row{}
	var order []string
	for _, b := range bindings {
		id := b["c"].Value
		r, ok := byItem[id]
		if !ok {
			r = &row{Name: b["name"].Value, ISO: b["iso"].Value}
			byItem[id] = r
			order = append(order, id)
		}
		set := func(dst *string, key string) {
			if *dst == "" {
				*dst = b[key].Value
			}
		}
		set(&r.Capital, "capital")
		set(&r.Continent, "continent")
		set(&r.Languages, "langs")
		set(&r.Currency, "currency")
		set(&r.Maps, "maps")
		if a := b["article"].Value; r.Article == "" && a != "" {
			if t, err := url.PathUnescape(a[strings.LastIndex(a, "/")+1:]); err == nil {
				r.Article = t
			}
		}
		if n := b["nicks"].Value; r.Nickname == "" && n != "" {
			r.Nickname = strings.Split(n, "|")[0]
		}
		if v, err := strconv.ParseFloat(b["pop"].Value, 64); err == nil && int64(v) > r.Population {
			r.Population = int64(v)
		}
		if v, err := strconv.ParseFloat(b["area"].Value, 64); err == nil && v > r.Area {
			r.Area = v
		}
		if d := b["admitted"].Value; len(d) >= 4 {
			if y, err := strconv.Atoi(d[:4]); err == nil && (r.Admitted == 0 || y < r.Admitted) {
				r.Admitted = y
			}
		}
	}
	rows := make([]row, 0, len(order))
	for _, id := range order {
		rows = append(rows, *byItem[id])
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	return rows
}

var SummaryURL = "https://en.wikipedia.org/api/rest_v1/page/summary/"

func (p *Provider) pickPlace(ctx context.Context, list []row, country bool) (*Place, error) {
	if len(list) == 0 {
		return nil, errors.New("empty list")
	}
	var r row
	for _, i := range rand.Perm(len(list)) {
		r = list[i]
		if !p.seen(r.Name) {
			break
		}
	}
	p.remember(r.Name)
	pl := &Place{
		Name: r.Name, Capital: r.Capital, Population: r.Population, Continent: r.Continent,
		Nickname: r.Nickname, Admitted: r.Admitted, Map: locator(r.Maps, country),
	}
	if country {
		pl.AreaKm2, pl.Languages, pl.Currency = r.Area, r.Languages, r.Currency
		if r.ISO != "" {
			pl.Flag = "https://flagcdn.com/w320/" + strings.ToLower(r.ISO) + ".png"
		}
	}
	if r.Article != "" {
		var sum struct {
			Extract   string `json:"extract"`
			Thumbnail *struct {
				Source string `json:"source"`
			} `json:"thumbnail"`
		}
		if err := p.getJSON(ctx, SummaryURL+url.PathEscape(r.Article), nil, &sum); err == nil {
			pl.Summary = firstSentences(sum.Extract, 260)
			if sum.Thumbnail != nil {
				pl.Image = sum.Thumbnail.Source
			}
		}
	}
	return pl, nil
}

// firstSentences keeps whole sentences up to max characters.
func firstSentences(s string, max int) string {
	s = strings.TrimSpace(s)
	if len(s) <= max {
		return s
	}
	cut := 0
	for i := 0; i < len(s) && i < max; i++ {
		if s[i] == '.' && (i+1 == len(s) || s[i+1] == ' ') {
			cut = i + 1
		}
	}
	if cut == 0 {
		return strings.TrimSpace(s[:max]) + "…"
	}
	return s[:cut]
}

// locator picks the most useful "where is it" map from Wikidata's list:
// for a country the globe view, for a state the map of the whole US.
func locator(maps string, country bool) string {
	best, bestScore := "", 99
	for _, m := range strings.Split(maps, "|") {
		if m == "" {
			continue
		}
		name := strings.ToLower(m)
		score := 5
		if country {
			switch {
			case strings.Contains(name, "orthographic"):
				score = 0
			case strings.Contains(name, "globe"):
				score = 1
			case strings.Contains(name, "location") || strings.Contains(name, "locator") || strings.Contains(name, "_in_") || strings.Contains(name, "%20in%20"):
				score = 2
			}
		} else {
			switch {
			case strings.Contains(name, "zoom"):
				score = 3
			case strings.Contains(name, "united"):
				score = 0
			}
		}
		if score < bestScore {
			best, bestScore = m, score
		}
	}
	if best == "" {
		return ""
	}
	return strings.Replace(best, "http://", "https://", 1) + "?width=360"
}
