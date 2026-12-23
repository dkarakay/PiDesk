package photos

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/jpeg"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const page = `<html><script>AF_initDataCallback({data:[null,[` +
	`["AF1QipAAA",["https://lh3.googleusercontent.com/pw/AP1GczPhotoNumberOne_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",4032,3024,null]],` +
	`["AF1QipBBB",["https://lh3.googleusercontent.com/pw/AP1GczPhotoNumberTwo_bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",3024,4032,null,[1,2]],1702400000000,"h",-25200000]],` +
	`["AF1QipAAA",["https://lh3.googleusercontent.com/pw/AP1GczPhotoNumberOne_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",4032,3024,null]],` +
	`["https://lh3.googleusercontent.com/a/ACg8ocAvatarOfTheOwner",96,96],` +
	`["https://lh3.googleusercontent.com/pw/AP1GczTinyIconxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx",64,64]` +
	`]]});</script></html>`

func TestParse(t *testing.T) {
	got := Parse(page)
	if len(got) != 2 {
		t.Fatalf("want 2 photos, got %d: %+v", len(got), got)
	}
	if got[0].W != 4032 || got[0].H != 3024 || !strings.Contains(got[0].URL, "PhotoNumberOne") {
		t.Errorf("first: %+v", got[0])
	}
	if got[0].Taken != 0 || got[1].Taken != 1702400000 {
		t.Errorf("taken: %d %d", got[0].Taken, got[1].Taken)
	}
	if got[1].W != 3024 || got[1].H != 4032 {
		t.Errorf("second: %+v", got[1])
	}
}

func TestFetchErrorsHideLink(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ok" {
			w.Write([]byte(page))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	secret := srv.URL + "/private-album-token"
	p := &Provider{Albums: []string{secret}, Client: srv.Client()}
	_, err := p.Fetch(context.Background())
	if err == nil || strings.Contains(err.Error(), "private-album-token") {
		t.Fatalf("error must exist and hide the link: %v", err)
	}
	// One bad album does not hide the photos of a good one.
	p.Albums = []string{secret, srv.URL + "/ok"}
	v, err := p.Fetch(context.Background())
	if err != nil || len(v.(Photos).Items) != 2 {
		t.Fatalf("got %v %v", v, err)
	}
}

func TestSavedKeepsPhotosFromRemovedAlbums(t *testing.T) {
	dir := t.TempDir()
	s := &Store{Dir: dir, Client: &http.Client{Timeout: time.Second}, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	var buf bytes.Buffer
	jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 60, 40)), nil)
	for _, id := range []string{"aaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbb"} {
		os.WriteFile(filepath.Join(dir, id+".jpg"), buf.Bytes(), 0o644)
	}
	os.WriteFile(filepath.Join(dir, "cccccccccccccccccccc.jpg"), []byte("half a file"), 0o644)
	s.Sync([]Photo{{ID: "aaaaaaaaaaaaaaaaaaaa", URL: "u"}})
	got := s.Saved(map[string]bool{"aaaaaaaaaaaaaaaaaaaa": true})
	if len(got) != 1 || got[0].ID != "bbbbbbbbbbbbbbbbbbbb" || got[0].W != 60 || got[0].H != 40 {
		t.Fatalf("saved: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "bbbbbbbbbbbbbbbbbbbb.jpg")); err != nil {
		t.Fatal("a copy was deleted")
	}
}

func TestSheetAddsAlbums(t *testing.T) {
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/album", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(page)) })
	p := &Provider{Client: srv.Client(), Sheet: srv.URL + "/sheet.csv"}
	// The sheet lists links that the test server cannot serve as albums (real
	// hosts), so only check that they are found.
	mux.HandleFunc("/sheet.csv", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/csv")
		w.Write([]byte("Album,Note\nhttps://photos.app.goo.gl/AbC123xyz,trip\n\"x https://photos.google.com/share/AF1QipXYZ_abc?key=K-9\",\nhttps://photos.app.goo.gl/AbC123xyz,dup\n"))
	})
	links, err := p.sheetLinks(context.Background())
	if err != nil || len(links) != 2 || links[1] != "https://photos.google.com/share/AF1QipXYZ_abc?key=K-9" {
		t.Fatalf("links %v err %v", links, err)
	}
}

// An album page with a "next page" token: the rest comes from batchexecute.
func TestMorePages(t *testing.T) {
	photo := func(name string) string {
		return `["AF1Qip` + name + `",["https://lh3.googleusercontent.com/pw/AP1Gcz` + name + strings.Repeat("x", 44) + `",800,600,null]]`
	}
	album := `<script>AF_initDataCallback({key: 'ds:1', hash: '2', data:[null,[` + photo("One") + `],"TOKEN1",[]], sideChannel: {}});</script>`
	var got []string
	mux := http.NewServeMux()
	mux.HandleFunc("/share/ALBUM", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, album) })
	mux.HandleFunc("/batch", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		got = append(got, r.Form.Get("f.req"))
		data := `[null,[` + photo("Two") + `],"TOKEN2"]`
		if len(got) == 2 {
			data = `[null,[` + photo("Three") + `]]`
		}
		inner, _ := json.Marshal(data)
		io.WriteString(w, ")]}'\n\n123\n[[\"wrb.fr\",\"snAcKc\","+string(inner)+",null,null,null,\"generic\"]]\n")
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	old := pagesURL
	pagesURL = srv.URL + "/batch"
	defer func() { pagesURL = old }()

	p := &Provider{Albums: []string{srv.URL + "/share/ALBUM?key=KEY"}, Client: srv.Client()}
	v, err := p.Fetch(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if n := len(v.(Photos).Items); n != 3 {
		t.Fatalf("photos = %d, want 3", n)
	}
	if len(got) != 2 || !strings.Contains(got[0], `\"ALBUM\",\"TOKEN1\",null,\"KEY\"`) || !strings.Contains(got[1], "TOKEN2") {
		t.Fatalf("requests = %q", got)
	}
}
