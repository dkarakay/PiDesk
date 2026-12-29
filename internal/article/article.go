// Package article fetches the text of news stories, so the briefing can be
// written from what the articles actually say rather than from headlines
// alone. Google News links are turned into the publisher's link first.
package article

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

// MaxText is how much of an article is kept (characters).
const MaxText = 1500

const (
	maxPage  = 3 << 20 // bytes read from a page (after gzip)
	keepFor  = 24 * time.Hour
	failKeep = 3 * time.Hour
	plainUA  = "PiDesk/0.1 (home news display)"
	ua       = "Mozilla/5.0 (X11; Linux armv7l) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120 Safari/537.36"
)

type Reader struct {
	Client *http.Client

	mu    sync.Mutex
	cache map[string]entry // feed link → text ("" = could not read)
}

type entry struct {
	text string
	at   time.Time
}

// Text returns the start of the article behind link, or "" when it cannot
// be read. Results (and failures, for a while) are remembered.
func (r *Reader) Text(ctx context.Context, link string) string {
	if link == "" {
		return ""
	}
	r.mu.Lock()
	if e, ok := r.cache[link]; ok && (time.Since(e.at) < failKeep || (e.text != "" && time.Since(e.at) < keepFor)) {
		r.mu.Unlock()
		return e.text
	}
	r.mu.Unlock()

	text, err := r.read(ctx, link)
	if err != nil && ctx.Err() != nil {
		return "" // out of time: not the article's fault, try again next time
	}
	r.mu.Lock()
	if r.cache == nil {
		r.cache = map[string]entry{}
	}
	for k, e := range r.cache {
		if time.Since(e.at) > keepFor {
			delete(r.cache, k)
		}
	}
	r.cache[link] = entry{text, time.Now()}
	r.mu.Unlock()
	return text
}

func (r *Reader) read(ctx context.Context, link string) (string, error) {
	u := link
	if strings.Contains(link, "news.google.com/") && strings.Contains(link, "/articles/") {
		var err error
		if u, err = r.resolveGoogle(ctx, link); err != nil {
			return "", err
		}
	}
	// Some sites (ESPN) challenge browser-looking clients but serve plain
	// ones; others are the other way round: try both.
	var text string
	var err error
	for _, agent := range []string{ua, plainUA} {
		body, ctype, gerr := r.getAs(ctx, u, agent)
		if gerr != nil {
			err = gerr
			continue
		}
		if text = Extract(body, ctype); len(text) >= 200 {
			return text, nil
		}
	}
	if text != "" {
		return text, nil
	}
	return "", err
}

func (r *Reader) get(ctx context.Context, u string) ([]byte, string, error) {
	return r.getAs(ctx, u, ua)
}

func (r *Reader) getAs(ctx context.Context, u, agent string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Accept-Language", "en-US,en;q=0.8,tr;q=0.6")
	res, err := r.Client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("HTTP %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxPage))
	return b, res.Header.Get("Content-Type"), err
}

var (
	gnSig = regexp.MustCompile(`data-n-a-sg="([^"]+)"`)
	gnTS  = regexp.MustCompile(`data-n-a-ts="([^"]+)"`)
)

// GoogleDecodeURL is where Google News turns an article id into its link.
var GoogleDecodeURL = "https://news.google.com/_/DotsSplashUi/data/batchexecute"

// resolveGoogle finds the publisher's link behind a Google News article link.
func (r *Reader) resolveGoogle(ctx context.Context, link string) (string, error) {
	p, err := url.Parse(link)
	if err != nil {
		return "", err
	}
	id := p.Path[strings.LastIndex(p.Path, "/")+1:]
	page, _, err := r.get(ctx, "https://news.google.com/rss/articles/"+id)
	if err != nil {
		return "", err
	}
	sg, ts := gnSig.FindSubmatch(page), gnTS.FindSubmatch(page)
	if sg == nil || ts == nil {
		return "", errors.New("google news: no signature")
	}
	inner := fmt.Sprintf(`["garturlreq",[["X","X",["X","X"],null,null,1,1,"US:en",null,1,null,null,null,null,null,0,1],"X","X",1,[1,1,1],1,1,null,0,0,null,0],%q,%s,%q]`,
		id, ts[1], sg[1])
	freq, _ := json.Marshal([][]any{{[]any{"Fbv4je", inner, nil, "generic"}}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, GoogleDecodeURL,
		strings.NewReader(url.Values{"f.req": {string(freq)}}.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded;charset=UTF-8")
	req.Header.Set("User-Agent", ua)
	res, err := r.Client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return "", err
	}
	return decodeAnswer(string(b))
}

// decodeAnswer reads the link out of the batchexecute reply.
func decodeAnswer(s string) (string, error) {
	if i := strings.Index(s, "\n\n"); i >= 0 {
		s = s[i+2:]
	}
	var outer [][]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(s)), &outer); err != nil || len(outer) == 0 || len(outer[0]) < 3 {
		return "", errors.New("google news: unreadable answer")
	}
	inner, _ := outer[0][2].(string)
	var arr []any
	if json.Unmarshal([]byte(inner), &arr) != nil || len(arr) < 2 {
		return "", errors.New("google news: no link")
	}
	u, _ := arr[1].(string)
	if !strings.HasPrefix(u, "http") {
		return "", errors.New("google news: no link")
	}
	return u, nil
}

// Extract pulls the article's text out of a page: the JSON-LD articleBody
// when the page has one, else its paragraphs, after the description.
func Extract(page []byte, ctype string) string {
	rd, err := charset.NewReader(strings.NewReader(string(page)), ctype)
	if err != nil {
		rd = strings.NewReader(string(page))
	}
	z := html.NewTokenizer(rd)
	var desc, body string
	var paras []string
	var cur strings.Builder
	inP, inLD := 0, false
	skip := 0 // inside script/style/nav/footer/aside/figure
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		name, hasAttr := z.TagName()
		tag := string(name)
		switch tt {
		case html.StartTagToken, html.SelfClosingTagToken:
			attrs := map[string]string{}
			for hasAttr {
				var k, v []byte
				k, v, hasAttr = z.TagAttr()
				attrs[string(k)] = string(v)
			}
			switch tag {
			case "meta":
				if p := attrs["property"] + attrs["name"]; desc == "" && (p == "og:description" || p == "description") {
					desc = strings.TrimSpace(attrs["content"])
				}
			case "script":
				inLD = strings.Contains(attrs["type"], "ld+json")
				skip++
			case "style", "nav", "footer", "aside", "figure", "noscript", "header":
				skip++
			case "p":
				inP++
				cur.Reset()
			case "br":
				if inP > 0 {
					cur.WriteByte(' ')
				}
			}
		case html.EndTagToken:
			switch tag {
			case "script":
				inLD = false
				skip = max(0, skip-1)
			case "style", "nav", "footer", "aside", "figure", "noscript", "header":
				skip = max(0, skip-1)
			case "p":
				if inP > 0 {
					inP--
					if t := clean(cur.String()); skip == 0 && len(t) >= 60 {
						paras = append(paras, t)
					}
				}
			}
		case html.TextToken:
			if inLD && body == "" {
				body = ldBody(z.Text())
			} else if inP > 0 && skip == 0 {
				cur.Write(z.Text())
			}
		}
	}
	text := clean(body)
	if len(text) < 200 {
		text = strings.Join(paras, " ")
	}
	if d := clean(desc); d != "" && !strings.Contains(text, d[:min(len(d), 60)]) {
		text = d + " " + text
	}
	return cut(strings.TrimSpace(text), MaxText)
}

// ldBody finds "articleBody" in a JSON-LD block (an object, a list, or a @graph).
func ldBody(b []byte) string {
	var v any
	if json.Unmarshal(b, &v) != nil {
		return ""
	}
	var find func(any) string
	find = func(v any) string {
		switch x := v.(type) {
		case map[string]any:
			if s, ok := x["articleBody"].(string); ok && len(s) > 100 {
				return s
			}
			for _, k := range []string{"@graph", "mainEntity"} {
				if s := find(x[k]); s != "" {
					return s
				}
			}
		case []any:
			for _, e := range x {
				if s := find(e); s != "" {
					return s
				}
			}
		}
		return ""
	}
	return find(v)
}

var space = regexp.MustCompile(`\s+`)

func clean(s string) string {
	return strings.TrimSpace(space.ReplaceAllString(html.UnescapeString(s), " "))
}

func cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	s = string(r[:n])
	if i := strings.LastIndexAny(s, ".!?"); i > n/2 {
		return s[:i+1]
	}
	return s + "…"
}
