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
	"errors"
	"fmt"
	"io"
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
}

func (p *Provider) ID() string              { return "photos" }
func (p *Provider) Interval() time.Duration { return p.Every }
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
			continue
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
	return out, nil
}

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
	return Parse(string(body)), nil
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
