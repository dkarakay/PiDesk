package stocks

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Two days of closes; price today moved from the last close.
func fake(t *testing.T) *httptest.Server {
	d1, d2 := int64(1797000000), int64(1797000000+86400)
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sym := strings.TrimPrefix(r.URL.Path, "/v8/finance/chart/")
		cur, c1, c2, px := "USD", 100.0, 110.0, 121.0
		switch sym {
		case "THYAO.IS":
			cur, c1, c2, px = "TRY", 300, 300, 330
		case "TRYUSD=X":
			c1, c2, px = 0.03, 0.03, 0.03
		}
		fmt.Fprintf(w, `{"chart":{"result":[{"meta":{"currency":%q,"regularMarketPrice":%v,"regularMarketTime":%d,"gmtoffset":0,"shortName":%q},
			"timestamp":[%d,%d],"indicators":{"quote":[{"close":[%v,%v]}]}}]}}`, cur, px, d2+3600, sym, d1, d2, c1, c2)
	}))
}

func TestPortfolio(t *testing.T) {
	y := fake(t)
	defer y.Close()
	sheet := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"stocks":[{"symbol":"aapl","shares":2,"cost":50},{"symbol":"THYAO.IS","shares":100,"cost":200},{"symbol":"","shares":1}]}`)
	}))
	defer sheet.Close()
	p := &Provider{Sheet: sheet.URL, Client: http.DefaultClient, Yahoo: y.URL, now: func() time.Time { return time.Unix(1797000000+86400+7200, 0) }}
	v, err := p.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	s := v.(Stocks)
	if len(s.Holdings) != 2 || len(s.Markets) != len(Markets) {
		t.Fatalf("holdings %d markets %d", len(s.Holdings), len(s.Markets))
	}
	// AAPL 2×121 = 242; THYAO 100×330×0.03 = 990.
	if s.Total == nil || int(s.Total.Value) != 1232 {
		t.Fatalf("total %+v", s.Total)
	}
	if s.Holdings[0].Symbol != "THYAO.IS" || int(s.Holdings[0].DayPct) != 10 {
		t.Fatalf("first %+v", s.Holdings[0])
	}
	// The last bar is today, so the previous close is the bar before: 2×100 + 100×300×0.03 = 1100 → +132; cost 100 + 600 = 700.
	if int(s.Total.Day) != 132 || int(s.Total.Cost) != 700 {
		t.Fatalf("day %v cost %v", s.Total.Day, s.Total.Cost)
	}
	if n := len(s.Series); n < 2 || int(s.Series[n-1].V) != 1232 {
		t.Fatalf("series %+v", s.Series)
	}
}

func TestNoSheet(t *testing.T) {
	y := fake(t)
	defer y.Close()
	p := &Provider{Client: http.DefaultClient, Yahoo: y.URL}
	v, err := p.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if s := v.(Stocks); s.Total != nil || s.Note == "" || len(s.Markets) == 0 {
		t.Fatalf("%+v", s)
	}
}

func TestMergeLots(t *testing.T) {
	h := merge([]Holding{{Symbol: "aapl", Shares: 2, Cost: 100}, {Symbol: "AAPL ", Shares: 2, Cost: 200}, {Symbol: "VOO", Shares: 1}, {Symbol: "voo", Shares: 1, Cost: 5}, {Symbol: "X", Shares: 0}})
	if len(h) != 2 || h[0].Shares != 4 || h[0].Cost != 150 || h[1].Shares != 2 || h[1].Cost != 0 {
		t.Fatalf("%+v", h)
	}
}
