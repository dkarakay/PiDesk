package scores

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "racing/f1"):
			w.Write([]byte(`{"events":[{"name":"Etihad Airways Abu Dhabi Grand Prix","date":"2026-12-04T09:30Z","competitions":[
			 {"date":"2026-12-06T13:00Z","type":{"abbreviation":"Race"},"status":{"type":{"state":"post"}},"competitors":[
			  {"order":2,"athlete":{"shortName":"O. Piastri"}},{"order":1,"athlete":{"shortName":"M. Verstappen"}}]}]}]}`))
		case strings.Contains(r.URL.Path, "uefa.champions") && r.URL.Query().Get("dates") == "20261209":
			w.Write([]byte(`{"events":[
			 {"date":"2026-12-09T20:00Z","status":{"type":{"state":"post","shortDetail":"FT"}},"competitions":[{"competitors":[
			  {"homeAway":"home","score":"2","team":{"shortDisplayName":"Fenerbahce","displayName":"Fenerbahce"}},
			  {"homeAway":"away","score":"1","team":{"shortDisplayName":"Ajax","displayName":"AFC Ajax"}}]}]},
			 {"date":"2026-12-09T17:45Z","status":{"type":{"state":"post","shortDetail":"FT"}},"competitions":[{"competitors":[
			  {"homeAway":"home","score":"0","team":{"shortDisplayName":"Betis","displayName":"Real Betis"}},
			  {"homeAway":"away","score":"0","team":{"shortDisplayName":"Como","displayName":"Como"}}]}]}]}`))
		case strings.Contains(r.URL.Path, "mens-college"):
			w.Write([]byte(`{"events":[{"date":"2026-12-10T03:00Z","status":{"type":{"state":"post","shortDetail":"Final"}},"competitions":[{"competitors":[
			  {"homeAway":"home","score":"66","curatedRank":{"current":99},"team":{"abbreviation":"MD","displayName":"Maryland Terrapins"}},
			  {"homeAway":"away","score":"70","curatedRank":{"current":99},"team":{"abbreviation":"OSU","displayName":"Ohio State Buckeyes"}}]}]}]}`))
		default:
			w.Write([]byte(`{"events":[]}`))
		}
	}))
	defer srv.Close()
	BaseURL = srv.URL + "/"
	now := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	p := &Provider{Client: srv.Client(), Favorites: []string{"Fenerbahce"}, Now: func() time.Time { return now }}
	got, err := p.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	s := got.(Scores)
	if len(s.Leagues) != 2 || s.Leagues[0].Name != "Champions League" || !s.Leagues[0].Games[0].Fav || s.Leagues[0].Games[0].HomeScore != "2" {
		t.Fatalf("%+v", s)
	}
	if f1 := s.Leagues[1]; f1.Name != "F1" || f1.Games[0].Text != "M. Verstappen wins, O. Piastri" {
		t.Fatalf("%+v", f1)
	}
}
