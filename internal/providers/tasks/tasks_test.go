package tasks

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFetchAndDone(t *testing.T) {
	var done map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			json.NewDecoder(r.Body).Decode(&done)
			w.Write([]byte(`{"ok":true}`))
			return
		}
		if r.URL.Query().Get("action") != "tasks" {
			w.Write([]byte(`{"ok":true}`))
			return
		}
		w.Write([]byte(`{"tasks":[{"id":"a","list":"L","title":"No date"},{"id":"b","list":"L","title":"Later","due":"2026-12-20"},{"id":"c","list":"L","title":"Soon","due":"2026-12-09"}]}`))
	}))
	defer srv.Close()
	p := &Provider{URL: srv.URL + "/macros/s/SECRET/exec", Client: srv.Client(), Every: time.Minute}
	got, err := p.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	items := got.(Tasks).Items
	if len(items) != 3 || items[0].Title != "Soon" || items[1].Title != "Later" || items[2].Title != "No date" {
		t.Fatalf("%+v", items)
	}
	if err := p.Done(context.Background(), "L", "b"); err != nil || done["action"] != "taskDone" || done["id"] != "b" {
		t.Fatalf("%v %v", err, done)
	}
}

// An old script (Logs only) answers GET with no task list: say so, and
// never put the link in the error.
func TestOldScript(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<html>Script function not found: doGet</html>`))
	}))
	defer srv.Close()
	p := &Provider{URL: srv.URL + "/macros/s/SECRET/exec", Client: srv.Client()}
	_, err := p.Fetch(context.Background())
	if err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Fatalf("%v", err)
	}
}
