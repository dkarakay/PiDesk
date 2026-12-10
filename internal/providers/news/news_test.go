package news

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const rss = `<?xml version="1.0"?><rss version="2.0"><channel><title>BBC News - World</title>
<item><title>Newest story</title><pubDate>Wed, 09 Dec 2026 07:00:00 GMT</pubDate></item>
<item><title>Older story</title><pubDate>Tue, 08 Dec 2026 07:00:00 GMT</pubDate></item>
<item><title>Ancient story</title><pubDate>Mon, 01 Jun 2026 07:00:00 GMT</pubDate></item>
<item><title>Newest   story!</title><pubDate>Wed, 09 Dec 2026 06:00:00 GMT</pubDate></item>
</channel></rss>`

const gnews = `<?xml version="1.0"?><rss version="2.0"><channel><title>"Fenerbahçe" - Google News</title>
<item><title>Fenerbahçe kazandı - NTV Spor</title><pubDate>Wed, 09 Dec 2026 06:30:00 GMT</pubDate></item>
</channel></rss>`

func TestTopicsMergeSortDedupe(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/bbc"):
			w.Write([]byte(rss))
		case strings.HasPrefix(r.URL.Path, "/gnews"):
			w.Write([]byte(gnews))
		default:
			http.Error(w, "gone", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	p := &Provider{
		Topics: []Topic{
			{Name: "World", Feeds: []string{srv.URL + "/bbc", srv.URL + "/broken"}},
			{Name: "Sports", Feeds: []string{srv.URL + "/gnews?news.google.com"}},
		},
		PerTopic: 5, MaxAge: 72 * time.Hour, Every: time.Hour,
		Now: func() time.Time { return time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC) },
	}
	v, err := p.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	n := v.(*News)
	w := n.Topics[0].Items
	if len(w) != 2 || w[0].Title != "Newest story" || w[1].Title != "Older story" {
		t.Fatalf("world = %+v (want newest first, duplicate and too-old removed)", w)
	}
	if w[0].Source != "BBC News" {
		t.Errorf("source = %q", w[0].Source)
	}
	s := n.Topics[1].Items
	if len(s) != 1 || s[0].Title != "Fenerbahçe kazandı" || s[0].Source != "NTV Spor" {
		t.Fatalf("google news split wrong: %+v", s)
	}
}

func TestGoogleNewsSearchURL(t *testing.T) {
	u := GoogleNewsSearch("Fenerbahçe", "tr")
	if !strings.Contains(u, "q=Fenerbah%C3%A7e") || !strings.Contains(u, "ceid=TR:tr") {
		t.Fatal(u)
	}
	if !strings.Contains(GoogleNewsSearch("NBA", ""), "ceid=US:en") {
		t.Fatal("default region should be US English")
	}
}

func TestTopicsFromRows(t *testing.T) {
	if TopicsFromRows([][]string{{"https://photos.app.goo.gl/x"}}) != nil {
		t.Fatal("a tab without the Category header must be ignored")
	}
	got := TopicsFromRows([][]string{
		{"Category", "Search words or feed link", "Language"},
		{"Tucson", "Tucson", ""},
		{"Türkiye", "https://www.trthaber.com/manset_articles.rss", "Turkish"},
		{"tucson", "https://tucson.com/feed", ""},
		{"", "orphan", ""},
		{"Türkiye", "Ankara", "tr"},
	})
	if len(got) != 2 || got[0].Name != "Tucson" || len(got[0].Search) != 1 || len(got[0].Feeds) != 1 ||
		got[1].Lang != "tr" || len(got[1].Feeds) != 1 || got[1].Search[0] != "Ankara" {
		t.Fatalf("%+v", got)
	}
}
