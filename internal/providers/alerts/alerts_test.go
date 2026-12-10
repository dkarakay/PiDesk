package alerts

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"features":[
 {"properties":{"event":"Wind Advisory","severity":"Moderate","headline":"h1","ends":"2026-12-10T18:00:00-07:00"}},
 {"properties":{"event":"Wind Advisory","severity":"Moderate","headline":"dup"}},
 {"properties":{"event":"Flash Flood Warning","severity":"Severe","headline":"h2","expires":"2026-12-10T12:00:00-07:00"}}]}`))
	}))
	defer srv.Close()
	BaseURL = srv.URL
	got, err := (&Provider{Lat: 32.2, Lon: -110.9, Client: srv.Client()}).Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	a := got.(Alerts).Items
	if len(a) != 2 || a[0].Event != "Flash Flood Warning" || a[1].Ends == 0 || a[0].Ends == 0 {
		t.Fatalf("%+v", a)
	}
}
