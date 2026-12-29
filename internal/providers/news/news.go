// Package news collects headlines from RSS/Atom feeds, grouped into topics.
// A topic can list feed URLs and/or search keywords (turned into Google News
// search feeds), so new interests need only a line of config.
package news

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mmcdole/gofeed"
)

type Topic struct {
	Name   string
	Feeds  []string
	Search []string // keywords → Google News search feeds
	Lang   string   // "en" (default) or "tr": language/region for searches
	Skip   []string // headlines containing any of these words are left out
	// SearchTR are searches in Turkish (Türkiye news), for a mostly English
	// category that also wants some Turkish stories (say Turkish music).
	SearchTR []string
	Top      []string // headlines with any of these words go to the top (up to maxTop)
}

// maxTop: at most this many "top word" headlines are moved up, so one
// name can't take over a whole category.
const maxTop = 3

type Provider struct {
	Topics   []Topic
	PerTopic int // headlines kept per topic
	MaxAge   time.Duration
	Every    time.Duration
	Client   *http.Client
	Now      func() time.Time
	// FromSheet, if set, gives the topics from the Google Sheet's News tab;
	// they replace Topics when there are any.
	FromSheet func(ctx context.Context) ([]Topic, error)
}

func (p *Provider) ID() string              { return "news" }
func (p *Provider) Interval() time.Duration { return p.Every }

func (p *Provider) CacheKey() string {
	var b strings.Builder
	for _, t := range p.Topics {
		fmt.Fprintf(&b, "%s|%v|%v|%s|%v|%v|%v;", t.Name, t.Feeds, t.Search, t.Lang, t.Skip, t.SearchTR, t.Top)
	}
	return b.String()
}

// News is the payload sent to the screen.
type News struct {
	Topics []TopicItems `json:"topics"`
}

type TopicItems struct {
	Name  string `json:"name"`
	Lang  string `json:"lang,omitempty"`
	Items []Item `json:"items"`
}

type Item struct {
	Title     string `json:"title"`
	Source    string `json:"source"`
	Published int64  `json:"published"`         // unix seconds, 0 if unknown
	Snippet   string `json:"snippet,omitempty"` // first lines of the article (for the briefing)
	Image     string `json:"image,omitempty"`   // the story's picture, when the feed has one
	Link      string `json:"link,omitempty"`    // the story (for the briefing to read it)
}

// notNews: TV guides and "how to watch" posts, left out of every category.
var notNews = regexp.MustCompile(`(?i)(how to watch|where to watch|live ?stream|watch live|tv schedule|canlı izle|yayın akışı|hangi kanalda|şifresiz izle|maçı izle)`)

// GoogleNewsSearch builds a Google News RSS search URL for a keyword.
func GoogleNewsSearch(query, lang string) string {
	region := "hl=en-US&gl=US&ceid=US:en"
	if lang == "tr" {
		region = "hl=tr&gl=TR&ceid=TR:tr"
	}
	return "https://news.google.com/rss/search?q=" + url.QueryEscape(query) + "&" + region
}

type job struct {
	topic int
	url   string
}

func (p *Provider) Fetch(ctx context.Context) (any, error) {
	now := time.Now
	if p.Now != nil {
		now = p.Now
	}
	topics := p.Topics
	if p.FromSheet != nil {
		if ts, err := p.FromSheet(ctx); err == nil && len(ts) > 0 {
			topics = ts
		} // else: sheet unreadable or no News tab → the built-in list
	}
	var jobs []job
	for i, t := range topics {
		for _, f := range t.Feeds {
			jobs = append(jobs, job{i, f})
		}
		for _, q := range t.Search {
			jobs = append(jobs, job{i, GoogleNewsSearch(q, t.Lang)})
		}
		for _, q := range t.SearchTR {
			jobs = append(jobs, job{i, GoogleNewsSearch(q, "tr")})
		}
	}

	// Fetch a few feeds at a time: polite to the sites, gentle on the Pi.
	type result struct {
		topic int
		items []Item
		err   error
	}
	results := make(chan result, len(jobs))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			items, err := p.fetchFeed(ctx, j.url)
			results <- result{j.topic, items, err}
		}()
	}
	wg.Wait()
	close(results)

	// Per category, one list per feed: a category made of several feeds
	// (say Sports = football + NBA + F1) takes turns between them.
	byTopic := make([][][]Item, len(topics))
	var errs []error
	for r := range results {
		if r.err != nil {
			errs = append(errs, r.err)
			continue
		}
		byTopic[r.topic] = append(byTopic[r.topic], r.items)
	}
	if len(jobs) > 0 && len(errs) == len(jobs) {
		return nil, errors.Join(errs...)
	}

	out := &News{}
	cutoff := now().Add(-p.MaxAge)
	for i, t := range topics {
		items := interleave(byTopic[i])
		seen := map[string]bool{}
		kept := []Item{}
		items = topFirst(items, t.Top)
		for _, it := range items {
			if p.MaxAge > 0 && it.Published != 0 && time.Unix(it.Published, 0).Before(cutoff) {
				continue
			}
			k := normalize(it.Title)
			if k == "" || seen[k] || skipped(it, t.Skip) {
				continue
			}
			seen[k] = true
			kept = append(kept, it)
			if len(kept) == p.PerTopic {
				break
			}
		}
		out.Topics = append(out.Topics, TopicItems{Name: t.Name, Lang: t.Lang, Items: kept})
	}
	return out, nil
}

// skipped: the headline or snippet mentions one of the category's skip words.
func skipped(it Item, words []string) bool {
	text := strings.ToLower(it.Title + " " + it.Snippet)
	for _, w := range words {
		if w != "" && strings.Contains(text, strings.ToLower(w)) {
			return true
		}
	}
	return false
}

// topFirst moves up to maxTop headlines mentioning a top word to the front
// (newest first, as they come), keeping the rest in order.
func topFirst(items []Item, words []string) []Item {
	if len(words) == 0 {
		return items
	}
	var top, rest []Item
	for _, it := range items {
		if len(top) < maxTop && skipped(it, words) {
			top = append(top, it)
		} else {
			rest = append(rest, it)
		}
	}
	return append(top, rest...)
}

// interleave puts each feed newest first, then takes one from each in turn
// (feeds ordered by their newest story), so a busy feed can't crowd out the rest.
func interleave(feeds [][]Item) []Item {
	byDate := func(items []Item) {
		sort.SliceStable(items, func(a, b int) bool { return items[a].Published > items[b].Published })
	}
	var lists [][]Item
	for _, f := range feeds {
		if len(f) > 0 {
			byDate(f)
			lists = append(lists, f)
		}
	}
	sort.SliceStable(lists, func(a, b int) bool { return lists[a][0].Published > lists[b][0].Published })
	var out []Item
	for round := 0; ; round++ {
		added := false
		for _, l := range lists {
			if round < len(l) {
				out = append(out, l[round])
				added = true
			}
		}
		if !added {
			return out
		}
	}
}

const maxFeedBytes = 4 << 20

func (p *Provider) fetchFeed(ctx context.Context, u string) ([]Item, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux armv7l) PiDesk/0.1")
	client := p.Client
	if client == nil {
		client = http.DefaultClient
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", host(u), res.StatusCode)
	}
	feed, err := gofeed.NewParser().Parse(io.LimitReader(res.Body, maxFeedBytes))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", host(u), err)
	}

	feedSource := cleanSource(feed.Title)
	googleNews := strings.Contains(u, "news.google.com")
	var items []Item
	for _, e := range feed.Items {
		title := strings.TrimSpace(htmlSpace.ReplaceAllString(e.Title, " "))
		src := feedSource
		// Google News titles end in " - Source"; it also sends <source>.
		if googleNews {
			if i := strings.LastIndex(title, " - "); i > 0 {
				src = strings.TrimSpace(title[i+3:])
				title = strings.TrimSpace(title[:i])
			}
		}
		var pub int64
		if e.PublishedParsed != nil {
			pub = e.PublishedParsed.Unix()
		} else if e.UpdatedParsed != nil {
			pub = e.UpdatedParsed.Unix()
		}
		snippet := ""
		if !googleNews { // Google News descriptions only repeat the headline
			snippet = Snippet(e.Description, 300)
		}
		if title != "" && !notNews.MatchString(title) {
			items = append(items, Item{Title: title, Source: src, Published: pub, Snippet: snippet, Image: imageOf(e), Link: strings.TrimSpace(e.Link)})
		}
	}
	return items, nil
}

var htmlSpace = regexp.MustCompile(`\s+`)

var imgTag = regexp.MustCompile(`(?i)<img[^>]+src=["']([^"']+)["']`)

// imageOf finds a story's picture: the feed's image, an image enclosure,
// media:content / media:thumbnail, or the first <img> in the text.
func imageOf(e *gofeed.Item) string {
	ok := func(u string) string {
		u = strings.TrimSpace(html.UnescapeString(u))
		if strings.HasPrefix(u, "//") {
			u = "https:" + u
		}
		if !strings.HasPrefix(u, "http") || strings.Contains(u, "feedburner") || strings.Contains(u, "pixel") {
			return ""
		}
		u = strings.Replace(u, "http://", "https://", 1)
		return strings.Replace(u, "ichef.bbci.co.uk/ace/ws/240/", "ichef.bbci.co.uk/ace/ws/480/", 1)
		// (BBC sends 240 px pictures; 480 is sharper)
	}
	if e.Image != nil {
		if u := ok(e.Image.URL); u != "" {
			return u
		}
	}
	for _, en := range e.Enclosures {
		if strings.HasPrefix(en.Type, "image/") || (en.Type == "" && regexp.MustCompile(`(?i)\.(jpe?g|png|webp)`).MatchString(en.URL)) {
			if u := ok(en.URL); u != "" {
				return u
			}
		}
	}
	if media, found := e.Extensions["media"]; found {
		for _, kind := range []string{"content", "thumbnail", "group"} {
			for _, x := range media[kind] {
				cands := []map[string]string{x.Attrs}
				for _, kids := range x.Children {
					for _, k := range kids {
						cands = append(cands, k.Attrs)
					}
				}
				for _, a := range cands {
					if a["url"] != "" && (a["medium"] == "" || a["medium"] == "image") && !strings.HasPrefix(a["type"], "video") {
						if u := ok(a["url"]); u != "" {
							return u
						}
					}
				}
			}
		}
	}
	for _, s := range []string{e.Content, e.Description} {
		if m := imgTag.FindStringSubmatch(s); m != nil {
			if u := ok(m[1]); u != "" {
				return u
			}
		}
	}
	return ""
}

// cleanSource turns feed titles like "BBC News - World" or
// "NPR Topics: News" into a short label.
func cleanSource(s string) string {
	s = strings.TrimSpace(s)
	for _, sep := range []string{" - ", " | ", ": ", " – "} {
		if i := strings.Index(s, sep); i > 0 {
			s = s[:i]
		}
	}
	if len(s) > 28 {
		s = s[:28]
	}
	return s
}

var nonWord = regexp.MustCompile(`[^\p{L}\p{N}]+`)

func normalize(t string) string {
	return strings.TrimSpace(nonWord.ReplaceAllString(strings.ToLower(t), " "))
}

func host(u string) string {
	if pu, err := url.Parse(u); err == nil {
		return pu.Host
	}
	return "feed"
}

var htmlTag = regexp.MustCompile(`<[^>]*>`)

// Snippet turns an RSS description into plain text of at most max bytes,
// cut at a word boundary.
func Snippet(s string, max int) string {
	s = html.UnescapeString(htmlTag.ReplaceAllString(s, " "))
	s = strings.TrimSpace(htmlSpace.ReplaceAllString(s, " "))
	if len(s) <= max {
		return s
	}
	cut := strings.LastIndex(s[:max], " ")
	if cut < max/2 {
		cut = max
	}
	return strings.TrimSpace(s[:cut]) + "…"
}

// TopicsFromRows reads the sheet's News tab. The first row must be a header
// whose first cell is "Category"; then one row per source:
//
//	Category | Search words or feed link | Language (tr, optional)
//	  | Skip words (optional, comma-separated: headlines mentioning them are left out)
//	  | Top words (optional, comma-separated: headlines mentioning them go first)
//
// A "tr" row in an otherwise English category searches Turkish news just
// for that row (say Turkish music in Music).
// Rows with the same category are merged; a cell starting with http is a
// feed, anything else Google News search words.
func TopicsFromRows(rows [][]string) []Topic {
	if len(rows) == 0 || len(rows[0]) == 0 || !strings.EqualFold(strings.TrimSpace(strings.TrimPrefix(rows[0][0], "\ufeff")), "category") {
		return nil // not a News tab (Google returns the first tab when there is none)
	}
	var out []Topic
	index := map[string]int{}
	enRow := map[int]bool{} // a category with any non-Turkish row stays English
	for _, r := range rows[1:] {
		cell := func(i int) string {
			if i < len(r) {
				return strings.TrimSpace(r[i])
			}
			return ""
		}
		name, src, lang := cell(0), cell(1), strings.ToLower(cell(2))
		words := func(i int) (out []string) {
			for _, w := range strings.Split(cell(i), ",") {
				if w = strings.TrimSpace(w); w != "" {
					out = append(out, w)
				}
			}
			return out
		}
		skip, top := words(3), words(4)
		if name == "" || (src == "" && len(skip) == 0 && len(top) == 0) {
			continue
		}
		if strings.HasPrefix(lang, "tr") || strings.HasPrefix(lang, "turk") {
			lang = "tr"
		} else {
			lang = ""
		}
		i, ok := index[strings.ToLower(name)]
		if !ok {
			i = len(out)
			index[strings.ToLower(name)] = i
			out = append(out, Topic{Name: name})
		}
		enRow[i] = enRow[i] || lang != "tr"
		out[i].Skip = append(out[i].Skip, skip...)
		out[i].Top = append(out[i].Top, top...)
		if src == "" {
			continue
		}
		if strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") {
			out[i].Feeds = append(out[i].Feeds, src)
		} else if lang == "tr" {
			out[i].SearchTR = append(out[i].SearchTR, src)
		} else {
			out[i].Search = append(out[i].Search, src)
		}
	}
	// A category of only Turkish searches is a Turkish category.
	for i := range out {
		if !enRow[i] {
			out[i].Search, out[i].SearchTR, out[i].Lang = out[i].SearchTR, nil, "tr"
		}
	}
	return out
}
