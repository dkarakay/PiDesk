package facts

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPickModels(t *testing.T) {
	got := PickModels([]string{"gemini-2.5-flash", "gemini-3.6-flash", "gemini-3.10-flash", "gemini-3.8-flash-preview",
		"gemini-flash-latest", "gemini-flash-lite-latest", "gemini-3.5-flash-lite"})
	want := []string{"gemini-flash-latest", "gemini-flash-lite-latest", "gemini-3.10-flash"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("got %v want %v", got, want)
	}
	if got := PickModels([]string{"gemini-3.6-flash"}); len(got) != 1 || got[0] != "gemini-3.6-flash" {
		t.Errorf("only stable: %v", got)
	}
}

func TestParseRowsMergesDuplicates(t *testing.T) {
	type v = struct {
		Value string `json:"value"`
	}
	b := []map[string]struct {
		Value string `json:"value"`
	}{
		{"c": v{"Q1"}, "name": v{"Latvia"}, "capital": v{"Riga"}, "pop": v{"1800000"}, "iso": v{"LV"},
			"article": v{"https://en.wikipedia.org/wiki/Latvia"}},
		{"c": v{"Q1"}, "name": v{"Latvia"}, "pop": v{"1900000"}},
		{"c": v{"Q2"}, "name": v{"Georgia"}, "admitted": v{"1788-01-02T00:00:00Z"}, "nicks": v{"Peach State|Empire State of the South"},
			"article": v{"https://en.wikipedia.org/wiki/Georgia_(U.S._state)"}},
	}
	rows := parseRows(b)
	if len(rows) != 2 {
		t.Fatalf("rows: %+v", rows)
	}
	g, l := rows[0], rows[1]
	if l.Population != 1900000 || l.Capital != "Riga" || l.Article != "Latvia" {
		t.Errorf("latvia: %+v", l)
	}
	if g.Admitted != 1788 || g.Nickname != "Peach State" || g.Article != "Georgia_(U.S._state)" {
		t.Errorf("georgia: %+v", g)
	}
}

func TestFetchAllSourcesAndKeyStaysInHeader(t *testing.T) {
	const key = "AIzaTESTKEY_must_not_leak_000000000"
	mux := http.NewServeMux()
	mux.HandleFunc("/otd/", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"selected":[{"text":"Something happened.","year":1941,"pages":[{"titles":{"normalized":"Thing"},"thumbnail":{"source":"https://img/x.jpg"}}]}]}`))
	})
	mux.HandleFunc("/sparql", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("query")
		var rows []string
		if strings.Contains(q, "Q35657") {
			for i := 0; i < 50; i++ {
				rows = append(rows, `{"c":{"value":"S`+string(rune('A'+i%26))+string(rune('a'+i/26))+`"},"name":{"value":"State"},"capital":{"value":"Cap"},"admitted":{"value":"1912-02-14T00:00:00Z"}}`)
			}
		} else {
			for i := 0; i < 120; i++ {
				rows = append(rows, `{"c":{"value":"C`+string(rune('A'+i%26))+string(rune('a'+i/26))+`"},"name":{"value":"Land"},"iso":{"value":"JP"},"capital":{"value":"Tokyo"},"pop":{"value":"123"}}`)
			}
		}
		w.Write([]byte(`{"results":{"bindings":[` + strings.Join(rows, ",") + `]}}`))
	})
	var sawKeyInURL bool
	mux.HandleFunc("/gem/", func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.String(), key) {
			sawKeyInURL = true
		}
		if r.Header.Get("x-goog-api-key") != key {
			w.WriteHeader(403)
			w.Write([]byte(`{"error":{"status":"PERMISSION_DENIED"}}`))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/models") {
			w.Write([]byte(`{"models":[{"name":"models/gemini-3.6-flash","supportedGenerationMethods":["generateContent"]}]}`))
			return
		}
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(r.URL.Path, "gemini-3.6-flash:generateContent") || !strings.Contains(string(body), "responseSchema") {
			w.WriteHeader(400)
			return
		}
		ans, _ := json.Marshal(map[string]string{"title": "Short title", "fact": "A true fact."})
		out, _ := json.Marshal(map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{map[string]string{"text": string(ans)}}}}}})
		w.Write(out)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	OnThisDayURL = srv.URL + "/otd/%02d/%02d"
	SPARQLURL = srv.URL + "/sparql"
	SummaryURL = srv.URL + "/none/"
	GeminiBase = srv.URL + "/gem"

	p := &Provider{Client: srv.Client(), Location: time.UTC,
		Gemini: &Gemini{Key: key, Model: "auto", Client: srv.Client()},
		Now:    func() time.Time { return time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC) }}
	v, err := p.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	f := v.(Facts)
	if f.OnThisDay == nil || f.OnThisDay.Year != 1941 || f.OnThisDay.Image == "" {
		t.Errorf("otd: %+v", f.OnThisDay)
	}
	if f.Country == nil || f.Country.Flag != "https://flagcdn.com/w320/jp.png" || f.Country.Capital != "Tokyo" {
		t.Errorf("country: %+v", f.Country)
	}
	if f.State == nil || f.State.Admitted != 1912 {
		t.Errorf("state: %+v", f.State)
	}
	if f.AI == nil || f.AI.Title != "Short title" {
		t.Errorf("ai: %+v (notes %v)", f.AI, f.Notes)
	}
	if sawKeyInURL {
		t.Error("API key appeared in a URL")
	}

	// The same day again: the same facts, nothing asked.
	if again, _ := p.Fetch(context.Background()); again.(Facts).AI == nil || again.(Facts).AI.Title != "Short title" {
		t.Errorf("same day: %+v", again)
	}

	// A bad key (on a new day): the rest still shows, and the note never contains the key.
	p.last = nil
	p.Gemini = &Gemini{Key: "wrong-key-wrong-key-wrong", Client: srv.Client()}
	v, err = p.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	f = v.(Facts)
	if f.AI != nil || f.Country == nil || len(f.Notes) == 0 || strings.Contains(strings.Join(f.Notes, " "), "wrong-key") {
		t.Errorf("bad key handling: ai=%v notes=%v", f.AI, f.Notes)
	}
}

// A used-up free quota rests that model: later calls send nothing until the
// reset (a daily limit: midnight Pacific).
func TestQuotaRests(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(429)
		w.Write([]byte(`{"error":{"status":"RESOURCE_EXHAUSTED","message":"Quota exceeded for quota id: GenerateRequestsPerDayPerProjectPerModel-FreeTier"}}`))
	}))
	defer srv.Close()
	GeminiBase = srv.URL
	g := &Gemini{Key: "k", Model: "m", Client: srv.Client()}
	var out map[string]any
	if err := g.JSON(context.Background(), "p", nil, 0, &out); !errors.Is(err, ErrQuota) || calls != 1 {
		t.Fatalf("%v, %d calls", err, calls)
	}
	if err := g.JSON(context.Background(), "p", nil, 0, &out); !errors.Is(err, ErrQuota) || calls != 1 {
		t.Fatalf("second call reached Gemini: %v, %d calls", err, calls)
	}
	now := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC) // 02:00 in California
	if r := restUntil("PerDay", now); r.Sub(now) < 21*time.Hour || r.Sub(now) > 23*time.Hour {
		t.Fatalf("daily rest until %v", r)
	}
	if r := restUntil("PerMinute", now); r.Sub(now) > 2*time.Minute {
		t.Fatalf("per-minute rest until %v", r)
	}
}
