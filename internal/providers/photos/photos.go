// Package photos lists the pictures in Google Photos shared albums and keeps
// a screen-sized copy of each on disk (Store), so the slideshow loads from
// the SD card and works offline. New photos are downloaded in the background;
// saved copies are kept for good, so photos from an album that was removed
// keep showing.
//
// Google offers no API for this any more (the Library API only sees photos an
// app uploaded itself), so this reads the album's public share page, which
// embeds every photo as ["https://lh3.googleusercontent.com/pw/…", width,
// height, …]. Anyone with an album link can see it; the link lives in
// secrets.toml and never appears in errors or logs.
package photos

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"pidesk/internal/sheet"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Photo struct {
	ID  string `json:"id"`  // stable name of the local copy: /photos/<id>
	URL string `json:"url"` // base URL: append "=w800-h480" etc. for a size
	W   int    `json:"w"`
	H   int    `json:"h"`
	// When it was taken (unix seconds; 0 = unknown). The album data gives
	// it right after the picture: [url, w, h, …], <ms timestamp>, …
	Taken int64 `json:"taken,omitempty"`
}

type Photos struct {
	Items []Photo `json:"items"`
}

type Provider struct {
	Albums []string
	Sheet  string // Google Sheet (published or link-shared) listing more album links
	Every  time.Duration
	Client *http.Client
	Store  *Store // nil = no local copies (photos load straight from Google)
	Log    *slog.Logger
}

func (p *Provider) ID() string              { return "photos" }
func (p *Provider) Interval() time.Duration { return p.Every }

// Timeout: big albums take many pages (and the Pi is slow).
func (p *Provider) Timeout() time.Duration { return 10 * time.Minute }
func (p *Provider) CacheKey() string {
	return fmt.Sprintf("v2|%x", sha256.Sum256([]byte(strings.Join(p.Albums, "\n")+"\n"+p.Sheet)))
}

// The photo entries in the page's embedded data.

var entryRE = regexp.MustCompile(`\["(https://lh3\.googleusercontent\.com/pw/[A-Za-z0-9_\-]{40,})",(\d+),(\d+)`)

func (p *Provider) Fetch(ctx context.Context) (any, error) {
	var out Photos
	seen := map[string]bool{}
	var errs []error
	albums := p.Albums
	if p.Sheet != "" {
		links, err := p.sheetLinks(ctx)
		if err != nil {
			errs = append(errs, fmt.Errorf("sheet: %w", err))
		}
		for _, l := range links {
			if !slices.Contains(albums, l) {
				albums = append(albums, l)
			}
		}
	}
	for i, album := range albums {
		items, err := p.fetchOne(ctx, album)
		if err != nil {
			errs = append(errs, fmt.Errorf("album %d: %w", i+1, err))
			if p.Log != nil {
				p.Log.Warn("photos: album failed", "album", i+1, "err", err) // never the link
			}
			continue
		}
		if p.Log != nil {
			p.Log.Info("photos: album read", "album", i+1, "photos", len(items)) // never the link
		}
		for _, it := range items {
			if !seen[it.URL] {
				seen[it.URL] = true
				out.Items = append(out.Items, it)
			}
		}
	}
	if len(out.Items) == 0 {
		if len(errs) > 0 {
			return nil, errors.Join(errs...)
		}
		return nil, errors.New("no photos found in the album(s)")
	}
	// Shuffle once per refresh so the slideshow is not always album order.
	rand.Shuffle(len(out.Items), func(i, j int) { out.Items[i], out.Items[j] = out.Items[j], out.Items[i] })
	if p.Store != nil {
		p.Store.Sync(out.Items)
		// Photos saved earlier from albums no longer listed stay in the show.
		inAlbums := make(map[string]bool, len(out.Items))
		for _, it := range out.Items {
			inAlbums[it.ID] = true
		}
		extra := p.Store.Saved(inAlbums)
		out.Items = append(out.Items, extra...)
		rand.Shuffle(len(out.Items), func(i, j int) { out.Items[i], out.Items[j] = out.Items[j], out.Items[i] })
	}
	// Every page gets this list (and the TV / web over the internet): a fresh
	// random sample each refresh, not all of them (16,000 photos = 4 MB).
	if len(out.Items) > SendMax {
		out.Items = out.Items[:SendMax]
	}
	return out, nil
}

// SendMax is how many photos the pages get per refresh.
var SendMax = 1000

func (p *Provider) fetchOne(ctx context.Context, album string) ([]Photo, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", album, nil)
	if err != nil {
		return nil, errors.New("bad album link")
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux armv7l) PiDesk")
	req.Header.Set("Accept-Language", "en")
	resp, err := p.Client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // drop the URL
		}
		return nil, fmt.Errorf("download: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("HTTP %d (is the album link shared?)", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, fmt.Errorf("download: %v", err)
	}
	items := Parse(string(body))
	// The page holds only the first ~300 photos; ask for the rest the way the
	// album page does when scrolled. If that fails, keep what we have.
	if more, err := p.morePages(ctx, resp.Request.URL, string(body)); err == nil {
		items = append(items, more...)
	} else if p.Log != nil {
		p.Log.Warn("photos: rest of album not loaded", "err", err) // never the link
	}
	return items, nil
}

var (
	ds1RE    = regexp.MustCompile(`(?s)AF_initDataCallback\(\{key: 'ds:1'.*?data:(.*?), sideChannel`)
	shareRE  = regexp.MustCompile(`/share/([A-Za-z0-9_\-]+)`)
	pagesURL = "https://photos.google.com/_/PhotosUi/data/batchexecute?rpcids=snAcKc&hl=en&rt=c"
)

// morePages follows the album's "next page" tokens (Google's own, unofficial
// album request). At most 60 pages (~18,000 photos).
func (p *Provider) morePages(ctx context.Context, page *url.URL, body string) ([]Photo, error) {
	m := ds1RE.FindStringSubmatch(body)
	sm := shareRE.FindStringSubmatch(page.Path)
	key := page.Query().Get("key")
	if m == nil || sm == nil || key == "" {
		return nil, errors.New("album page not understood")
	}
	tok := nextToken(m[1])
	var items []Photo
	for n := 0; tok != "" && n < 60; n++ {
		arg, _ := json.Marshal([]any{sm[1], tok, nil, key})
		freq, _ := json.Marshal([][]any{{[]any{"snAcKc", string(arg), nil, "generic"}}})
		req, err := http.NewRequestWithContext(ctx, "POST", pagesURL, strings.NewReader(url.Values{"f.req": {string(freq)}}.Encode()))
		if err != nil {
			return items, err
		}
		req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux armv7l) PiDesk")
		req.Header.Set("Accept-Language", "en")
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded;charset=UTF-8")
		resp, err := p.Client.Do(req)
		if err != nil {
			var ue *url.Error
			if errors.As(err, &ue) {
				err = ue.Err
			}
			return items, fmt.Errorf("page %d: %v", n+2, err)
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 {
			return items, fmt.Errorf("page %d: HTTP %d", n+2, resp.StatusCode)
		}
		data, ok := pageData(string(raw))
		if !ok {
			return items, fmt.Errorf("page %d: answer not understood", n+2)
		}
		items = append(items, Parse(data)...)
		tok = nextToken(data)
	}
	return items, nil
}

// pageData pulls the album data (itself JSON in a string) out of a
// batchexecute answer: lines like [["wrb.fr","snAcKc","<json>",…]].
func pageData(raw string) (string, bool) {
	for _, line := range strings.Split(raw, "\n") {
		if !strings.HasPrefix(line, `[["wrb.fr"`) {
			continue
		}
		var outer [][]any
		if json.Unmarshal([]byte(line), &outer) != nil || len(outer) == 0 || len(outer[0]) < 3 {
			return "", false
		}
		s, ok := outer[0][2].(string)
		return s, ok
	}
	return "", false
}

// nextToken reads the album data's third element: the next page's token.
func nextToken(data string) string {
	var d []json.RawMessage
	if json.Unmarshal([]byte(data), &d) != nil || len(d) < 3 {
		return ""
	}
	var tok string
	json.Unmarshal(d[2], &tok)
	return tok
}

// Parse pulls the photo entries out of an album page.
func Parse(page string) []Photo {
	var items []Photo
	seen := map[string]bool{}
	for _, ix := range entryRE.FindAllStringSubmatchIndex(page, -1) {
		m := []string{page[ix[0]:ix[1]], page[ix[2]:ix[3]], page[ix[4]:ix[5]], page[ix[6]:ix[7]]}
		if seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		w, _ := strconv.Atoi(m[2])
		h, _ := strconv.Atoi(m[3])
		if w < 200 || h < 200 { // icons, avatars
			continue
		}
		ph := Photo{ID: idOf(m[1]), URL: m[1], W: w, H: h}
		if ms := takenAfter(page, ix[1]); ms > 631152000000 && ms < time.Now().Add(48*time.Hour).UnixMilli() {
			ph.Taken = ms / 1000 // between 1990 and now
		}
		items = append(items, ph)
	}
	return items
}

// ------------------------------------------------------------ sheet links --

var (
	albumLinkRE = regexp.MustCompile(`https://(?:photos\.app\.goo\.gl/[A-Za-z0-9]+|photos\.google\.com/share/[A-Za-z0-9_\-]+(?:\?key=[A-Za-z0-9_\-]+)?)`)
)

// sheetLinks reads every album link anywhere in the sheet.
func (p *Provider) sheetLinks(ctx context.Context) ([]string, error) {
	rows, err := sheet.Read(ctx, p.Client, p.Sheet, "Albums") // no Albums tab: the first tab
	if err != nil {
		return nil, err
	}
	var links []string
	for _, row := range rows {
		for _, cell := range row {
			for _, l := range albumLinkRE.FindAllString(cell, -1) {
				if !slices.Contains(links, l) {
					links = append(links, l)
				}
			}
		}
	}
	return links, nil
}

// takenAfter reads the number that follows the picture's [url, w, h, …]
// array (which starts just before pos): the time it was taken, in ms.
func takenAfter(page string, pos int) int64 {
	depth, inStr := 1, false
	for i := pos; i < len(page) && i < pos+4000; i++ {
		c := page[i]
		switch {
		case inStr:
			if c == '\\' {
				i++
			} else if c == '"' {
				inStr = false
			}
		case c == '"':
			inStr = true
		case c == '[':
			depth++
		case c == ']':
			depth--
			if depth == 0 {
				j := i + 1
				if j < len(page) && page[j] == ',' {
					j++
					k := j
					for k < len(page) && k-j < 16 && page[k] >= '0' && page[k] <= '9' {
						k++
					}
					if n, err := strconv.ParseInt(page[j:k], 10, 64); err == nil {
						return n
					}
				}
				return 0
			}
		}
	}
	return 0
}
