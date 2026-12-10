// Package scores reads recent results, live games and today's fixtures from
// ESPN's public scoreboards, for the score strip under the news.
package scores

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

var BaseURL = "https://site.api.espn.com/apis/site/v2/sports/"

type Scores struct {
	Leagues []League `json:"leagues"`
}

type League struct {
	Name  string `json:"name"`
	Games []Game `json:"games"`
}

type Game struct {
	Home      string `json:"home"`
	Away      string `json:"away"`
	HomeScore string `json:"homeScore,omitempty"`
	AwayScore string `json:"awayScore,omitempty"`
	State     string `json:"state"`            // pre, in, post
	Detail    string `json:"detail,omitempty"` // "FT", "Q3 5:21", "Final/OT"
	Start     int64  `json:"start"`            // unix seconds
	Fav       bool   `json:"fav,omitempty"`
	Text      string `json:"text,omitempty"` // races: "Verstappen wins, Piastri 2nd"
}

type source struct {
	Path, Name string
	College    bool // only ranked teams and favorites (there are dozens of games a day)
	Race       bool
	Max        int  // games kept (0: perLeague)
	OnlyFav    bool // only games with a favorite team
}

var Sources = []source{
	{Path: "soccer/uefa.champions", Name: "Champions League"},
	{Path: "soccer/uefa.europa", Name: "Europa League"},
	{Path: "soccer/eng.1", Name: "Premier League"},
	{Path: "soccer/tur.1", Name: "Süper Lig"},
	{Path: "basketball/mens-college-basketball", Name: "College Basketball", College: true, Max: 3},
	{Path: "racing/f1", Name: "F1", Race: true},
	{Path: "basketball/nba", Name: "NBA", OnlyFav: true, Max: 2}, // the Rockets
}

type Provider struct {
	Every     time.Duration
	Client    *http.Client
	Favorites []string // team names to put first ("Fenerbahce", "Arizona Wildcats")
	Now       func() time.Time
}

func (p *Provider) ID() string              { return "scores" }
func (p *Provider) Interval() time.Duration { return p.Every }
func (p *Provider) CacheKey() string        { return "v2|" + strings.Join(p.Favorites, ",") }
func (p *Provider) Timeout() time.Duration  { return 2 * time.Minute }

const perLeague = 4

func (p *Provider) Fetch(ctx context.Context) (any, error) {
	now := time.Now()
	if p.Now != nil {
		now = p.Now()
	}
	et, _ := time.LoadLocation("America/New_York") // ESPN's scoreboard days
	if et == nil {
		et = time.UTC
	}
	days := []string{now.In(et).AddDate(0, 0, -1).Format("20060102"), now.In(et).Format("20060102")}
	out := Scores{Leagues: []League{}}
	var errs int
	for _, s := range Sources {
		var games []Game
		if s.Race {
			g, err := p.race(ctx, s, now)
			if err != nil {
				errs++
			} else if g != nil {
				games = append(games, *g)
			}
		} else {
			for _, d := range days {
				q := "?dates=" + d
				if s.College {
					q += "&groups=50"
				}
				g, err := p.board(ctx, s, q)
				if err != nil {
					errs++
					continue
				}
				games = append(games, g...)
			}
		}
		if !s.Race { // a race result stays up a few days (race() decides)
			games = pick(games, now)
			if s.Max > 0 && len(games) > s.Max {
				games = games[:s.Max]
			}
		}
		if len(games) > 0 {
			out.Leagues = append(out.Leagues, League{Name: s.Name, Games: games})
		}
	}
	if errs > 0 && len(out.Leagues) == 0 {
		return nil, fmt.Errorf("espn: %d scoreboards failed", errs)
	}
	// Leagues with a favorite's game first, then live ones; otherwise as listed.
	rank := func(l League) int {
		for _, g := range l.Games {
			if g.Fav {
				return 0
			}
		}
		for _, g := range l.Games {
			if g.State == "in" {
				return 1
			}
		}
		return 2
	}
	sort.SliceStable(out.Leagues, func(i, j int) bool { return rank(out.Leagues[i]) < rank(out.Leagues[j]) })
	return out, nil
}

// pick keeps finals from the last 36 hours, live games and games starting in
// the next 18 hours: favorites, live, latest results, then the next kickoffs.
func pick(games []Game, now time.Time) []Game {
	seen := map[string]bool{}
	var kept []Game
	for _, g := range games {
		key := g.Home + "|" + g.Away + "|" + fmt.Sprint(g.Start)
		if seen[key] {
			continue
		}
		seen[key] = true
		start := time.Unix(g.Start, 0)
		switch g.State {
		case "post":
			if now.Sub(start) > 36*time.Hour {
				continue
			}
		case "pre":
			if start.Sub(now) > 18*time.Hour || now.Sub(start) > 6*time.Hour {
				continue
			}
		}
		kept = append(kept, g)
	}
	order := map[string]int{"in": 0, "post": 1, "pre": 2}
	sort.SliceStable(kept, func(i, j int) bool {
		a, b := kept[i], kept[j]
		if a.Fav != b.Fav {
			return a.Fav
		}
		if order[a.State] != order[b.State] {
			return order[a.State] < order[b.State]
		}
		if a.State == "pre" {
			return a.Start < b.Start
		}
		return a.Start > b.Start
	})
	if len(kept) > perLeague {
		kept = kept[:perLeague]
	}
	return kept
}

type competitor struct {
	HomeAway string `json:"homeAway"`
	Score    string `json:"score"`
	Order    int    `json:"order"`
	Team     struct {
		Abbr  string `json:"abbreviation"`
		Short string `json:"shortDisplayName"`
		Full  string `json:"displayName"`
	} `json:"team"`
	Athlete struct {
		Name  string `json:"displayName"`
		Short string `json:"shortName"`
	} `json:"athlete"`
	Rank *struct {
		Current int `json:"current"`
	} `json:"curatedRank"`
}

type status struct {
	Type struct {
		State  string `json:"state"`
		Detail string `json:"shortDetail"`
	} `json:"type"`
}

type event struct {
	Name         string `json:"name"`
	Date         string `json:"date"`
	Status       status `json:"status"`
	Competitions []struct {
		Date   string `json:"date"`
		Status status `json:"status"`
		Type   struct {
			Abbr string `json:"abbreviation"`
		} `json:"type"`
		Competitors []competitor `json:"competitors"`
	} `json:"competitions"`
}

func (p *Provider) get(ctx context.Context, u string) ([]event, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("espn: HTTP %d", resp.StatusCode)
	}
	var body struct {
		Events []event `json:"events"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	return body.Events, nil
}

func when(s string) int64 {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04Z07:00", "2006-01-02T15:04Z"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Unix()
		}
	}
	return 0
}

func (p *Provider) fav(names ...string) bool {
	for _, n := range names {
		for _, f := range p.Favorites {
			if f != "" && strings.Contains(strings.ToLower(n), strings.ToLower(f)) {
				return true
			}
		}
	}
	return false
}

func (p *Provider) board(ctx context.Context, s source, query string) ([]Game, error) {
	events, err := p.get(ctx, BaseURL+s.Path+"/scoreboard"+query)
	if err != nil {
		return nil, err
	}
	var games []Game
	for _, e := range events {
		if len(e.Competitions) == 0 {
			continue
		}
		c := e.Competitions[0]
		var home, away *competitor
		for i := range c.Competitors {
			if c.Competitors[i].HomeAway == "home" {
				home = &c.Competitors[i]
			} else {
				away = &c.Competitors[i]
			}
		}
		if home == nil || away == nil {
			continue
		}
		g := Game{
			Home: name(home, s.College), Away: name(away, s.College),
			State: e.Status.Type.State, Detail: e.Status.Type.Detail, Start: when(e.Date),
			Fav: p.fav(home.Team.Full, away.Team.Full),
		}
		if g.State != "pre" {
			g.HomeScore, g.AwayScore = home.Score, away.Score
		}
		ranked := func(c *competitor) bool { return c.Rank != nil && c.Rank.Current > 0 && c.Rank.Current <= 25 }
		if s.OnlyFav && !g.Fav {
			continue
		}
		if s.College && !g.Fav && !ranked(home) && !ranked(away) {
			continue
		}
		games = append(games, g)
	}
	return games, nil
}

// name: the short club name ("Arsenal", "Fenerbahce"); for college teams the
// abbreviation keeps the strip short ("ARIZ").
func name(c *competitor, college bool) string {
	if college && c.Team.Abbr != "" {
		return c.Team.Abbr
	}
	if c.Team.Short != "" {
		return c.Team.Short
	}
	return c.Team.Abbr
}

// race: the last Grand Prix result (up to 4 days old) or the next race start.
func (p *Provider) race(ctx context.Context, s source, now time.Time) (*Game, error) {
	events, err := p.get(ctx, BaseURL+s.Path+"/scoreboard")
	if err != nil {
		return nil, err
	}
	for _, e := range events {
		for _, c := range e.Competitions {
			if c.Type.Abbr != "Race" {
				continue
			}
			g := Game{Home: strings.TrimPrefix(strings.TrimPrefix(e.Name, "Etihad Airways "), "Formula 1 "), State: c.Status.Type.State, Start: when(c.Date)}
			start := time.Unix(g.Start, 0)
			switch g.State {
			case "post":
				if now.Sub(start) > 96*time.Hour {
					return nil, nil
				}
				sort.Slice(c.Competitors, func(i, j int) bool { return c.Competitors[i].Order < c.Competitors[j].Order })
				var top []string
				for i, d := range c.Competitors {
					if i == 3 {
						break
					}
					n := d.Athlete.Short
					if n == "" {
						n = d.Athlete.Name
					}
					top = append(top, n)
				}
				if len(top) > 0 {
					g.Text = top[0] + " wins"
					if len(top) > 1 {
						g.Text += ", " + strings.Join(top[1:], ", ")
					}
				}
			case "pre":
				if start.Sub(now) > 72*time.Hour {
					return nil, nil
				}
			}
			return &g, nil
		}
	}
	return nil, nil
}
