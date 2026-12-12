package briefing

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pidesk/internal/providers/facts"
	"pidesk/internal/providers/news"
)

// Categories without enough new headlines keep their summary: Gemini is
// asked only about the ones that changed.
func TestKeepsUnchangedCategories(t *testing.T) {
	calls := 0
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var req struct {
			Contents []struct{ Parts []struct{ Text string } }
		}
		json.NewDecoder(r.Body).Decode(&req)
		prompt := req.Contents[0].Parts[0].Text
		var topics []map[string]any
		for _, name := range []string{"World", "Tech"} {
			if strings.Contains(prompt, "## "+name+"\n") {
				asked = append(asked, name)
				topics = append(topics, map[string]any{"topic": name, "items": []map[string]any{{"headline": name + " story", "summary": "s", "ref": 1}}})
			}
		}
		b, _ := json.Marshal(map[string]any{"overview": "o", "topics": topics})
		json.NewEncoder(w).Encode(map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{map[string]string{"text": string(b)}}}}}})
	}))
	defer srv.Close()
	facts.GeminiBase = srv.URL
	items := func(prefix string, n int) []news.Item {
		var out []news.Item
		for i := 0; i < n; i++ {
			out = append(out, news.Item{Title: prefix + string(rune('a'+i))})
		}
		return out
	}
	cur := news.News{Topics: []news.TopicItems{{Name: "World", Items: items("w", 10)}, {Name: "Tech", Items: items("t", 10)}}}
	clock := time.Date(2026, 12, 10, 6, 0, 0, 0, time.UTC)
	p := &Provider{Gemini: &facts.Gemini{Key: "k", Model: "m", Client: srv.Client()}, Times: []string{"07:00", "18:00"}, Loc: time.UTC,
		Now:  func() time.Time { return clock },
		News: func() (news.News, time.Time, bool) { return cur, time.Now(), true }}

	if _, err := p.Fetch(context.Background()); err != nil || calls != 1 {
		t.Fatalf("first: %v, %d calls", err, calls)
	}
	// Before 07:00: no new briefing, whatever the news.
	cur.Topics[1].Items = append(items("z", 5), cur.Topics[1].Items[:5]...)
	clock = clock.Add(30 * time.Minute)
	if _, err := p.Fetch(context.Background()); err != nil || calls != 1 {
		t.Fatalf("before 07:00: %v, %d calls", err, calls)
	}
	cur.Topics[1].Items = items("t", 10)
	clock = clock.Add(time.Hour) // 07:30
	// One new World headline, four new Tech ones: only Tech is rewritten.
	cur.Topics[0].Items = append(items("x", 1), cur.Topics[0].Items[:9]...)
	cur.Topics[1].Items = append(items("y", 4), cur.Topics[1].Items[:6]...)
	asked = nil
	got, err := p.Fetch(context.Background())
	if err != nil || calls != 2 || len(asked) != 1 || asked[0] != "Tech" {
		t.Fatalf("second: %v, %d calls, asked %v", err, calls, asked)
	}
	if b := got.(Briefing); len(b.Topics) != 2 || b.Topics[0].Topic != "World" || b.Overview != "o" {
		t.Fatalf("%+v", b)
	}
}

func TestSoftNewsLast(t *testing.T) {
	b := Briefing{Topics: []Topic{{Topic: "World", Items: []Item{
		{Headline: "Five killed in bus crash"}, {Headline: "New park opens"}, {Headline: "Ceasefire talks", Grim: true}, {Headline: "Deprem: 3 kişi hayatını kaybetti"}, {Headline: "Budget passes"},
	}}}}
	softNews(&b)
	var got []bool
	for _, it := range b.Topics[0].Items {
		got = append(got, it.Grim)
	}
	if want := []bool{false, false, true, true, true}; fmt.Sprint(got) != fmt.Sprint(want) || b.Topics[0].Items[0].Headline != "New park opens" {
		t.Fatalf("order: %v %+v", got, b.Topics[0].Items)
	}
}
