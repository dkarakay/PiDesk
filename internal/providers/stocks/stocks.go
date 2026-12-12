// Package stocks shows your holdings (from the sheet's "Stocks" tab, read
// through deploy/sheet-script.gs) and a few markets, with prices from Yahoo
// Finance (free, no key). Holdings in other currencies are counted in USD.
package stocks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// Markets shown under the portfolio.
var Markets = []Market{
	{"^GSPC", "S&P 500"}, {"^IXIC", "Nasdaq"}, {"XU100.IS", "BIST 100"}, {"GC=F", "Gold"},
}

type Market struct{ Symbol, Name string }

type Holding struct {
	Symbol string  `json:"symbol"`
	Shares float64 `json:"shares"`
	Cost   float64 `json:"cost,omitempty"` // buy price per share, in the stock's currency
}

type Stocks struct {
	Holdings []Row   `json:"holdings"`
	Total    *Total  `json:"total,omitempty"`
	Series   []Point `json:"series,omitempty"` // total value (USD) per day, last year
	Markets  []Row   `json:"markets"`
	Note     string  `json:"note,omitempty"` // why there is no portfolio
}

type Row struct {
	Symbol   string    `json:"symbol"`
	Name     string    `json:"name"`
	Currency string    `json:"currency"`
	Price    float64   `json:"price"`
	DayPct   float64   `json:"dayPct"`
	Shares   float64   `json:"shares,omitempty"`
	Value    float64   `json:"value,omitempty"`   // USD
	GainPct  float64   `json:"gainPct,omitempty"` // vs buy price
	HasCost  bool      `json:"hasCost,omitempty"`
	Spark    []float64 `json:"spark,omitempty"` // last month's closes
}

type Total struct {
	Value   float64 `json:"value"`
	Day     float64 `json:"day"`
	DayPct  float64 `json:"dayPct"`
	Cost    float64 `json:"cost,omitempty"`
	Gain    float64 `json:"gain,omitempty"`
	GainPct float64 `json:"gainPct,omitempty"`
}

type Point struct {
	T int64   `json:"t"` // day (unix, UTC midnight)
	V float64 `json:"v"`
}

type Provider struct {
	Sheet  string // the sheet script's link ("" = markets only); secret: never logged
	Client *http.Client
	Yahoo  string // base URL (tests)
	now    func() time.Time

	mu      sync.Mutex
	last    *Stocks
	lastAt  time.Time
	holdAt  time.Time
	holding []Holding
	holdErr string
}

func (p *Provider) ID() string       { return "stocks" }
func (p *Provider) CacheKey() string { return "v1" }

// Interval: every 15 minutes; the fetch itself skips weekends and nights.
func (p *Provider) Interval() time.Duration { return 15 * time.Minute }

func (p *Provider) clock() time.Time {
	if p.now != nil {
		return p.now()
	}
	return time.Now()
}

// quiet: no exchange we show is open (weekend, or US night outside BIST hours).
func quiet(t time.Time) bool {
	ny, _ := time.LoadLocation("America/New_York")
	if ny == nil {
		return false
	}
	n := t.In(ny)
	if n.Weekday() == time.Saturday || n.Weekday() == time.Sunday {
		return true
	}
	h := n.Hour()
	return h >= 18 && h < 24 // BIST opens ~02:00-03:00 New York time
}

func (p *Provider) Fetch(ctx context.Context) (any, error) {
	now := p.clock()
	p.mu.Lock()
	if p.last != nil && quiet(now) && now.Sub(p.lastAt) < 3*time.Hour {
		s := *p.last
		p.mu.Unlock()
		return s, nil // markets closed: prices don't move
	}
	p.mu.Unlock()

	hold, note := p.holdings(ctx, now)
	syms := map[string]bool{}
	for _, h := range hold {
		syms[h.Symbol] = true
	}
	for _, m := range Markets {
		syms[m.Symbol] = true
	}
	charts := map[string]*chart{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	get := func(sym string) {
		defer wg.Done()
		sem <- struct{}{}
		defer func() { <-sem }()
		c, err := p.quote(ctx, sym)
		if err == nil {
			mu.Lock()
			charts[sym] = c
			mu.Unlock()
		}
	}
	for s := range syms {
		wg.Add(1)
		go get(s)
	}
	wg.Wait()
	// Exchange rates for holdings not in USD.
	fx := map[string]*chart{}
	for _, h := range hold {
		if c := charts[h.Symbol]; c != nil && c.Currency != "USD" && fx[c.Currency] == nil {
			if r, err := p.chart(ctx, c.Currency+"USD=X"); err == nil {
				fx[c.Currency] = r
			}
		}
	}
	if len(charts) == 0 {
		return nil, errors.New("yahoo finance: no prices")
	}

	out := Stocks{Note: note}
	for _, m := range Markets {
		if c := charts[m.Symbol]; c != nil {
			out.Markets = append(out.Markets, c.row(m.Name, 22))
		}
	}
	var tot Total
	var prevTot float64
	costAll := true
	for _, h := range hold {
		c := charts[h.Symbol]
		if c == nil {
			out.Holdings = append(out.Holdings, Row{Symbol: h.Symbol, Name: "no price", Shares: h.Shares})
			continue
		}
		rate, prevRate := 1.0, 1.0
		if c.Currency != "USD" {
			r := fx[c.Currency]
			if r == nil {
				continue // can't count it in USD
			}
			rate, prevRate = r.Price, r.prev()
		}
		row := c.row(c.Name, 22)
		row.Shares, row.Value = h.Shares, h.Shares*c.Price*rate
		if h.Cost > 0 {
			row.GainPct, row.HasCost = (c.Price/h.Cost-1)*100, true
			tot.Cost += h.Shares * h.Cost * rate
		} else {
			costAll = false
		}
		tot.Value += row.Value
		prevTot += h.Shares * c.prev() * prevRate
		out.Holdings = append(out.Holdings, row)
	}
	sort.SliceStable(out.Holdings, func(i, j int) bool { return out.Holdings[i].Value > out.Holdings[j].Value })
	if len(out.Holdings) > 0 {
		tot.Day = tot.Value - prevTot
		if prevTot > 0 {
			tot.DayPct = tot.Day / prevTot * 100
		}
		if costAll && tot.Cost > 0 {
			tot.Gain, tot.GainPct = tot.Value-tot.Cost, (tot.Value/tot.Cost-1)*100
		} else {
			tot.Cost = 0
		}
		out.Total = &tot
		out.Series = series(hold, charts, fx, tot.Value, now)
	}
	p.mu.Lock()
	p.last, p.lastAt = &out, now
	p.mu.Unlock()
	return out, nil
}

// holdings: from the sheet, at most once an hour.
func (p *Provider) holdings(ctx context.Context, now time.Time) ([]Holding, string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.Sheet == "" {
		return nil, "To see your portfolio here, set up the sheet script (see README)."
	}
	if !p.holdAt.IsZero() && now.Sub(p.holdAt) < time.Hour {
		return p.holding, p.holdErr
	}
	h, err := p.readSheet(ctx)
	p.holdAt = now
	if err != nil {
		p.holdErr = err.Error()
		return p.holding, p.holdErr // keep the last good list
	}
	p.holding, p.holdErr = h, ""
	if len(h) == 0 {
		p.holdErr = `Add your stocks to the "Stocks" tab of your sheet: Symbol, Shares, Buy price.`
	}
	return p.holding, p.holdErr
}

func (p *Provider) readSheet(ctx context.Context) ([]Holding, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", p.Sheet+"?action=stocks", nil)
	if err != nil {
		return nil, errors.New("sheet script: bad link")
	}
	resp, err := p.Client.Do(req)
	if err != nil {
		return nil, errors.New("sheet script: unreachable")
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var out struct {
		Stocks *[]Holding `json:"stocks"`
	}
	if resp.StatusCode != 200 || json.Unmarshal(body, &out) != nil {
		return nil, fmt.Errorf("sheet script: HTTP %d", resp.StatusCode)
	}
	if out.Stocks == nil {
		return nil, errors.New(`Update the sheet script (paste the new one, deploy a new version), then add your stocks to its "Stocks" tab.`)
	}
	return merge(*out.Stocks), nil
}

// merge: one holding per symbol; several buys (lots) of the same stock add up,
// with their average buy price (left out if any lot has none).
func merge(in []Holding) []Holding {
	var h []Holding
	at := map[string]int{}
	for _, s := range in {
		s.Symbol = strings.ToUpper(strings.TrimSpace(s.Symbol))
		if s.Symbol == "" || s.Shares <= 0 {
			continue
		}
		i, ok := at[s.Symbol]
		if !ok {
			at[s.Symbol] = len(h)
			h = append(h, s)
			continue
		}
		o := &h[i]
		if o.Cost > 0 && s.Cost > 0 {
			o.Cost = (o.Cost*o.Shares + s.Cost*s.Shares) / (o.Shares + s.Shares)
		} else {
			o.Cost = 0
		}
		o.Shares += s.Shares
	}
	return h
}

type chart struct {
	Symbol   string
	Name     string
	Currency string
	Price    float64
	Days     []int64 // UTC midnight of each close
	Closes   []float64
	Time     int64 // last price time
	off      int64 // exchange's offset from UTC (s)
}

// prev: the last close before the latest trading day.
func (c *chart) prev() float64 {
	n := len(c.Closes)
	if n == 0 {
		return c.Price
	}
	today := day(c.Time + c.off)
	if c.Days[n-1] == today && n >= 2 {
		return c.Closes[n-2]
	}
	return c.Closes[n-1]
}

func (c *chart) row(name string, spark int) Row {
	r := Row{Symbol: c.Symbol, Name: name, Currency: c.Currency, Price: c.Price}
	if pv := c.prev(); pv > 0 {
		r.DayPct = (c.Price/pv - 1) * 100
	}
	from := max(0, len(c.Closes)-spark)
	r.Spark = append([]float64(nil), c.Closes[from:]...)
	return r
}

// quote: a symbol's chart, or one worked out for symbols Yahoo doesn't list.
func (p *Provider) quote(ctx context.Context, sym string) (*chart, error) {
	if sym == "ALTIN.S1" { // Darphane gold certificate: 0.01 g of gold, in lira
		return p.goldCert(ctx)
	}
	return p.chart(ctx, sym)
}

const gramsPerOunce = 31.1034768

func (p *Provider) goldCert(ctx context.Context) (*chart, error) {
	g, err := p.chart(ctx, "GC=F")
	if err != nil {
		return nil, err
	}
	fx, err := p.chart(ctx, "TRY=X") // lira per dollar
	if err != nil {
		return nil, err
	}
	per := func(gold, rate float64) float64 { return gold / gramsPerOunce * 0.01 * rate }
	c := &chart{Symbol: "ALTIN.S1", Name: "Gold certificate (0.01 g)", Currency: "TRY", Time: g.Time, off: g.off,
		Price: per(g.Price, fx.Price)}
	j := 0
	for i, d := range g.Days {
		for j+1 < len(fx.Days) && fx.Days[j+1] <= d {
			j++
		}
		if len(fx.Days) > 0 && fx.Days[j] <= d {
			c.Days = append(c.Days, d)
			c.Closes = append(c.Closes, per(g.Closes[i], fx.Closes[j]))
		}
	}
	return c, nil
}

func day(unix int64) int64 { return unix - ((unix%86400)+86400)%86400 }

func (p *Provider) chart(ctx context.Context, sym string) (*chart, error) {
	base := p.Yahoo
	if base == "" {
		base = "https://query1.finance.yahoo.com"
	}
	u := base + "/v8/finance/chart/" + url.PathEscape(sym) + "?range=1y&interval=1d"
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux) PiDesk")
	resp, err := p.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("yahoo %s: HTTP %d", sym, resp.StatusCode)
	}
	var raw struct {
		Chart struct {
			Result []struct {
				Meta struct {
					Currency  string  `json:"currency"`
					Price     float64 `json:"regularMarketPrice"`
					Time      int64   `json:"regularMarketTime"`
					Offset    int64   `json:"gmtoffset"`
					ShortName string  `json:"shortName"`
					LongName  string  `json:"longName"`
				} `json:"meta"`
				Timestamp  []int64 `json:"timestamp"`
				Indicators struct {
					Quote []struct {
						Close []*float64 `json:"close"`
					} `json:"quote"`
				} `json:"indicators"`
			} `json:"result"`
		} `json:"chart"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&raw); err != nil || len(raw.Chart.Result) == 0 {
		return nil, fmt.Errorf("yahoo %s: no data", sym)
	}
	r := raw.Chart.Result[0]
	c := &chart{Symbol: sym, Currency: r.Meta.Currency, Price: r.Meta.Price, Time: r.Meta.Time, off: r.Meta.Offset, Name: r.Meta.ShortName}
	if c.Name == "" {
		c.Name = r.Meta.LongName
	}
	if c.Name == "" {
		c.Name = sym
	}
	if len(r.Indicators.Quote) > 0 {
		cl := r.Indicators.Quote[0].Close
		for i, ts := range r.Timestamp {
			if i < len(cl) && cl[i] != nil && !math.IsNaN(*cl[i]) {
				c.Days = append(c.Days, day(ts+c.off))
				c.Closes = append(c.Closes, *cl[i])
			}
		}
	}
	if c.Price == 0 && len(c.Closes) > 0 {
		c.Price = c.Closes[len(c.Closes)-1]
	}
	if c.Price == 0 {
		return nil, fmt.Errorf("yahoo %s: no price", sym)
	}
	return c, nil
}

// series: the total value in USD for each day of the last year, with today's
// value last. Days a market was closed carry the last close forward.
func series(hold []Holding, charts, fx map[string]*chart, now float64, t time.Time) []Point {
	daySet := map[int64]bool{}
	for _, h := range hold {
		if c := charts[h.Symbol]; c != nil {
			for _, d := range c.Days {
				daySet[d] = true
			}
		}
	}
	days := make([]int64, 0, len(daySet))
	for d := range daySet {
		days = append(days, d)
	}
	sort.Slice(days, func(i, j int) bool { return days[i] < days[j] })
	at := func(c *chart, d int64) (float64, bool) {
		i := sort.Search(len(c.Days), func(i int) bool { return c.Days[i] > d }) - 1
		if i < 0 {
			return 0, false
		}
		return c.Closes[i], true
	}
	var out []Point
	for _, d := range days {
		v, ok := 0.0, true
		for _, h := range hold {
			c := charts[h.Symbol]
			if c == nil {
				continue
			}
			px, has := at(c, d)
			if !has {
				ok = false // before this stock's history starts
				break
			}
			rate := 1.0
			if c.Currency != "USD" {
				r := fx[c.Currency]
				if r == nil {
					continue
				}
				if rate, has = at(r, d); !has {
					ok = false
					break
				}
			}
			v += h.Shares * px * rate
		}
		if ok {
			out = append(out, Point{T: d, V: math.Round(v*100) / 100})
		}
	}
	today := day(t.Unix())
	if n := len(out); n > 0 && out[n-1].T == today {
		out[n-1].V = math.Round(now*100) / 100
	} else {
		out = append(out, Point{T: today, V: math.Round(now*100) / 100})
	}
	return out
}
