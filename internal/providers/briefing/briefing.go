// Package briefing writes the "Today" summary: Gemini reads the current news
// (headlines plus the article snippets the feeds include) and explains in a
// few plain sentences what is going on, topic by topic. Only public news text
// is sent; calendar and other personal data never leave the Pi.
package briefing

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"pidesk/internal/history"
	"pidesk/internal/providers/facts"
	"pidesk/internal/providers/news"
)

type Briefing struct {
	Overview string  `json:"overview"`
	Topics   []Topic `json:"topics"`
	NewsAt   int64   `json:"newsAt"`            // when the news it is based on was fetched (unix)
	Written  int64   `json:"written,omitempty"` // when Gemini last wrote it (unix)
}

type Topic struct {
	Topic string   `json:"topic"`
	Items []Item   `json:"items"`
	At    int64    `json:"at,omitempty"`   // when Gemini wrote it (unix)
	Seen  []string `json:"seen,omitempty"` // short hashes of the headlines it was written from
}

// A category's summary is kept until at least this many of its top headlines
// are new, or it is older than keepFor: no Gemini call for news it already covered.
const (
	newEnough = 3
	keepFor   = 6 * time.Hour
)

func seen(t news.TopicItems) []string {
	var out []string
	for i, it := range t.Items {
		if i == 10 {
			break
		}
		h := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(it.Title))))
		out = append(out, fmt.Sprintf("%x", h[:4]))
	}
	return out
}

func fresh(old []string, now []string) int {
	had := map[string]bool{}
	for _, s := range old {
		had[s] = true
	}
	n := 0
	for _, s := range now {
		if !had[s] {
			n++
		}
	}
	return n
}

type Item struct {
	Headline string `json:"headline"`
	Summary  string `json:"summary"`
	Ref      int    `json:"ref,omitempty"`   // which feed item (1-based) it is based on
	Image    string `json:"image,omitempty"` // that item's picture
	Grim     bool   `json:"grim,omitempty"`  // deaths, violence, disasters: shown last, not on Today
}

// grimWords mark a sad story when Gemini did not (summaries kept from before).
var grimWords = []string{
	"dies", "died", "dead", "death", "deaths", "killed", "kills", "killing", "murder", "shooting", "shot dead",
	"stabbing", "suicide", "massacre", "funeral", "fatal", "bodies", "body found", "victims", "crash kills",
	"earthquake", "wildfire", "flood", "bomb", "terror", "attack", "war ", "airstrike", "missile", "hostage",
	"öldü", "ölü", "ölüm", "hayatını kaybetti", "can verdi", "cinayet", "öldürüldü", "öldürdü", "cenaze",
	"intihar", "kaza", "yaralı", "deprem", "sel ", "yangın", "saldırı", "patlama", "şehit", "katliam", "bıçak",
}

func grimText(it Item) bool {
	t := " " + strings.ToLower(it.Headline+" "+it.Summary) + " "
	for _, w := range grimWords {
		if strings.Contains(t, " "+w) {
			return true
		}
	}
	return false
}

// softNews marks sad stories and moves them to the end of each category.
func softNews(b *Briefing) {
	for i := range b.Topics {
		items := b.Topics[i].Items
		for j := range items {
			items[j].Grim = items[j].Grim || grimText(items[j])
		}
		sort.SliceStable(items, func(a, c int) bool { return !items[a].Grim && items[c].Grim })
	}
}

type Provider struct {
	Gemini *facts.Gemini
	Every  time.Duration
	// News returns the latest news payload and when it was fetched.
	News    func() (news.News, time.Time, bool)
	History *history.Log
	Prev    func() (json.RawMessage, bool) // the last briefing (cache), for categories Gemini skips
	Log     *slog.Logger
	Times   []string // "07:00", "18:00": when to write a fresh one (local time)
	Loc     *time.Location
	Now     func() time.Time
	// Read returns the start of the article behind a story's link ("" when
	// it cannot be read), so Gemini writes from the article, not the headline.
	Read func(ctx context.Context, link string) string

	force atomic.Bool // "rewrite now": ignore the times and the kept summaries once

	lastKey string
	last    *Briefing
}

func (p *Provider) ID() string              { return "briefing" }
func (p *Provider) Interval() time.Duration { return 15 * time.Minute } // a cheap check; Gemini only at Times
func (p *Provider) Timeout() time.Duration  { return 12 * time.Minute } // reading the articles on slow Wi-Fi
func (p *Provider) CacheKey() string        { return "v6" }

// perTopic: stories per category given to Gemini (and articles read).
const perTopic = 8

func (p *Provider) Fetch(ctx context.Context) (any, error) {
	n, at, ok := p.News()
	if !ok || len(n.Topics) == 0 {
		return nil, errors.New("no news yet")
	}
	if p.last == nil && p.Prev != nil { // after a restart: start from the cached briefing
		if raw, ok := p.Prev(); ok {
			var b Briefing
			if json.Unmarshal(raw, &b) == nil && len(b.Topics) > 0 {
				softNews(&b)
				p.last = &b
			}
		}
	}
	// Between the set times the briefing stays as it is: no Gemini call.
	force := p.force.Swap(false)
	if p.last != nil && !force && !p.due(p.clock()) {
		return *p.last, nil
	}
	input := Input(n)
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(input)))
	if key == p.lastKey && p.last != nil && !force {
		return *p.last, nil // same headlines as last time: no need to ask again
	}
	prompt := `You write the "Today" news briefing for a home wall display, read at a glance.
Below are current news items grouped by topic: [number] headline | source, then "text:" with the start
of the article when it could be read.
Write:
- "overview": one English sentence (max 140 characters) on the most important thing happening today;
  prefer a story that is not about deaths, violence or disasters unless nothing else matters as much.
- "topics": one entry per topic below, in the same order and with exactly the same topic name.
  For each, give exactly 5 stories: the 5 most important or interesting ones. Each must be a different
  story: several items about the same event (one match, one transfer) are ONE story, merged into one
  summary with the best facts; give fewer only if the topic has fewer than 5 different real stories.
  Each story has:
  - "headline": max 60 characters. Say what actually happened and name who: the person, team, company
    or country. Never a teaser or a question ("X makes transfer choice" is wrong: say which player,
    which club; "AI solves huge problem" is wrong: say whose AI and what it did).
  - "summary": one or two plain sentences, max 160 characters, with the concrete facts from the text:
    who, what, where, when, and the key number (score, fee, amount, date). No vague words like
    "a player", "a club", "a company", "reportedly makes a decision": name them or leave the story out.
  - "ref": the [number] of the item the story is mainly based on.
  - "grim": true if the story is mainly about deaths, killings, violence, war, accidents or disasters.
  Not news, leave out: TV listings, "how to watch" or streaming guides, betting tips, quizzes,
  shopping deals, video-game simulations or predictions (e.g. Football Manager), and live blogs
  with no result. In "Football" topics, football means soccer: leave out American football (NFL). For a live blog or match report, give the result
  (score and who scored) as the story. If a game is still to come, say when and on which channel
  when the text says so.
  Prefer items with article text; use a headline-only item only if it is clear on its own.
  Each topic says its language: [write in Turkish] or [write in English]; write that topic's
  headlines and summaries in that language, whatever language its items are in (translate if needed).
Use ONLY the information given below; never add facts, numbers or names that are not in it.
No emojis.

` + input
	item := map[string]any{
		"type": "OBJECT",
		"properties": map[string]any{
			"headline": map[string]string{"type": "STRING"},
			"summary":  map[string]string{"type": "STRING"},
			"ref":      map[string]string{"type": "INTEGER"},
			"grim":     map[string]string{"type": "BOOLEAN"},
		},
		"required": []string{"headline", "summary"},
	}
	schema := map[string]any{
		"type": "OBJECT",
		"properties": map[string]any{
			"overview": map[string]string{"type": "STRING"},
			"topics": map[string]any{
				"type": "ARRAY",
				"items": map[string]any{
					"type": "OBJECT",
					"properties": map[string]any{
						"topic": map[string]string{"type": "STRING"},
						"items": map[string]any{"type": "ARRAY", "items": item},
					},
					"required": []string{"topic", "items"},
				},
			},
		},
		"required": []string{"overview", "topics"},
	}
	// Keep the summaries of categories without enough new headlines; ask
	// Gemini only about the rest, in groups (asked all at once, it covers
	// only a few of the 17 categories).
	now := p.clock()
	var b Briefing
	prev := map[string]Topic{}
	if p.last != nil {
		for _, t := range p.last.Topics {
			prev[strings.ToLower(t.Topic)] = t
		}
	}
	var todo []news.TopicItems
	top := map[string]bool{} // the first categories: the overview is about them
	for _, t := range n.Topics {
		if len(t.Items) == 0 {
			continue
		}
		if len(top) < 4 {
			top[strings.ToLower(t.Name)] = true
		}
		old, ok := prev[strings.ToLower(t.Name)]
		if ok && !force && len(old.Seen) > 0 && fresh(old.Seen, seen(t)) < newEnough && now.Sub(time.Unix(old.At, 0)) < keepFor {
			b.Topics = append(b.Topics, old)
			continue
		}
		todo = append(todo, t)
	}
	newOverview := p.last == nil || force
	for _, t := range todo {
		if top[strings.ToLower(t.Name)] {
			newOverview = true
		}
	}
	if !newOverview {
		b.Overview = p.last.Overview
	}
	texts := p.readArticles(ctx, todo)
	written := map[string]bool{}
	var firstErr error
	head := prompt[:len(prompt)-len(input)]
	const group = 6 // categories per request: fewer requests, still all covered
	for start := 0; start < len(todo); start += group {
		part := news.News{Topics: todo[start:min(start+group, len(todo))]}
		in := Input(part)
		if strings.TrimSpace(in) == "" {
			continue
		}
		if start > 0 {
			sleepCtx(ctx, 10*time.Second) // gentle on Gemini's per-minute limit
		}
		in = inputWith(part, texts)
		var got Briefing
		err := p.Gemini.JSON(ctx, head+in, schema, 0.3, &got)
		if err != nil && !errors.Is(err, facts.ErrQuota) { // one retry after a pause (a busy model); never on quota
			p.logf("briefing: group failed, retrying", "from", part.Topics[0].Name, "err", err)
			sleepCtx(ctx, 20*time.Second)
			got = Briefing{}
			err = p.Gemini.JSON(ctx, head+in, schema, 0.3, &got)
		}
		if err != nil {
			p.logf("briefing: group failed, keeping the previous summaries", "from", part.Topics[0].Name, "err", err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if b.Overview == "" {
			b.Overview = got.Overview
		}
		for i := range got.Topics {
			got.Topics[i].Topic = strings.TrimSpace(trimMark(got.Topics[i].Topic))
			for _, src := range part.Topics {
				if strings.EqualFold(src.Name, got.Topics[i].Topic) {
					got.Topics[i].At, got.Topics[i].Seen = now.Unix(), seen(src)
					written[strings.ToLower(src.Name)] = true
				}
			}
		}
		b.Topics = append(b.Topics, got.Topics...)
	}
	if b.Overview == "" && p.last != nil {
		b.Overview = p.last.Overview
	}
	if len(b.Topics) == 0 && firstErr != nil {
		return nil, firstErr
	}
	kept := b.Topics[:0]
	for _, t := range b.Topics {
		t.Topic = strings.TrimSpace(trimMark(t.Topic))
		if len(t.Items) > 5 {
			t.Items = t.Items[:5]
		}
		// The picture of the feed item each story is based on (kept summaries
		// keep theirs: the feed's order has moved on since).
		for _, src := range n.Topics {
			if written[strings.ToLower(t.Topic)] && strings.EqualFold(src.Name, t.Topic) {
				for i := range t.Items {
					if r := t.Items[i].Ref; r >= 1 && r <= len(src.Items) && r <= 10 {
						t.Items[i].Image = src.Items[r-1].Image
					}
				}
			}
		}
		if len(t.Items) > 0 {
			kept = append(kept, t)
		}
	}
	b.Topics = kept
	if len(b.Topics) == 0 {
		return nil, errors.New("gemini: empty briefing")
	}
	// Gemini sometimes leaves categories out: keep the last summary of those.
	if p.last != nil {
		have := map[string]bool{}
		for _, t := range b.Topics {
			have[strings.ToLower(t.Topic)] = true
		}
		for _, old := range p.last.Topics {
			if !have[strings.ToLower(old.Topic)] {
				b.Topics = append(b.Topics, old)
			}
		}
		// back in the news feed's order
		order := map[string]int{}
		for i, t := range n.Topics {
			order[strings.ToLower(t.Name)] = i
		}
		sort.SliceStable(b.Topics, func(i, j int) bool {
			oi, ok := order[strings.ToLower(b.Topics[i].Topic)]
			if !ok {
				oi = 1 << 20
			}
			oj, ok := order[strings.ToLower(b.Topics[j].Topic)]
			if !ok {
				oj = 1 << 20
			}
			return oi < oj
		})
	}
	b.NewsAt = at.Unix()
	b.Written = now.Unix()
	if len(written) == 0 && firstErr != nil && p.last != nil {
		b.Written = p.last.Written // nothing new got written (quota): try again at the next check
	}
	softNews(&b)
	p.lastKey, p.last = key, &b
	if p.Log != nil {
		p.Log.Info("briefing", "rewritten", len(written), "kept", len(b.Topics)-len(written))
	}
	if newOverview {
		p.History.Add(now, "briefing", "overview", "", b.Overview)
	}
	for _, t := range b.Topics {
		if !written[strings.ToLower(t.Topic)] {
			continue
		}
		for _, it := range t.Items {
			p.History.Add(now, "briefing", t.Topic, it.Headline, it.Summary)
		}
	}
	return b, nil
}

// readArticles reads the articles behind the top stories of the categories
// about to be written, a few at a time, within a time limit.
func (p *Provider) readArticles(ctx context.Context, topics []news.TopicItems) map[string]string {
	out := map[string]string{}
	if p.Read == nil {
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	var links []string
	for _, t := range topics {
		for i, it := range t.Items {
			if i == perTopic {
				break
			}
			if it.Link != "" {
				links = append(links, it.Link)
			}
		}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for _, l := range links {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			defer cancel()
			if t := p.Read(rctx, l); t != "" {
				mu.Lock()
				out[l] = t
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if p.Log != nil {
		p.Log.Info("briefing: articles read", "read", len(out), "of", len(links))
	}
	return out
}

// Input renders the news (headlines only): its hash says whether anything changed.
func Input(n news.News) string { return inputWith(n, nil) }

// inputWith renders the news for the prompt, with article text where read.
func inputWith(n news.News, texts map[string]string) string {
	var sb strings.Builder
	for _, t := range n.Topics {
		if len(t.Items) == 0 {
			continue
		}
		mark := " [write in English]"
		if t.Lang == "tr" {
			mark = " [write in Turkish]"
		}
		fmt.Fprintf(&sb, "## %s%s\n", t.Name, mark)
		for i, it := range t.Items {
			if i == perTopic {
				break
			}
			fmt.Fprintf(&sb, "- [%d] %s | %s\n", i+1, it.Title, it.Source)
			text := texts[it.Link]
			if text == "" {
				text = it.Snippet
			}
			if text != "" {
				sb.WriteString("  text: " + text + "\n")
			}
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

// FromRaw decodes the news payload as the hub stores it.
func FromRaw(raw json.RawMessage) (news.News, bool) {
	var n news.News
	if len(raw) == 0 || json.Unmarshal(raw, &n) != nil {
		return n, false
	}
	return n, true
}

// trimMark drops a language mark Gemini may copy into the topic name.
func trimMark(s string) string {
	s = strings.TrimSpace(s)
	for _, m := range []string{"[write in Turkish]", "[write in English]", "[Turkish]"} {
		s = strings.TrimSuffix(s, m)
	}
	return strings.TrimSpace(s)
}

func (p *Provider) logf(msg string, args ...any) {
	if p.Log != nil {
		p.Log.Warn(msg, args...)
	}
}

func sleepCtx(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func (p *Provider) clock() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

// due: one of the set times has passed since the briefing was last written.
func (p *Provider) due(now time.Time) bool {
	if p.last == nil || p.last.Written == 0 {
		return true
	}
	loc := p.Loc
	if loc == nil {
		loc = time.Local
	}
	now = now.In(loc)
	written := time.Unix(p.last.Written, 0)
	for _, day := range []int{0, -1} {
		for _, t := range p.Times {
			hm, err := time.Parse("15:04", t)
			if err != nil {
				continue
			}
			slot := time.Date(now.Year(), now.Month(), now.Day()+day, hm.Hour(), hm.Minute(), 0, 0, loc)
			if !slot.After(now) && written.Before(slot) {
				return true
			}
		}
	}
	return false
}

// RewriteNow makes the next fetch write a whole new briefing (all
// categories), whatever the time. For `make news-now`.
func (p *Provider) RewriteNow() { p.force.Store(true) }
