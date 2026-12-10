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
	"time"

	"pidesk/internal/history"
	"pidesk/internal/providers/facts"
	"pidesk/internal/providers/news"
)

type Briefing struct {
	Overview string  `json:"overview"`
	Topics   []Topic `json:"topics"`
	NewsAt   int64   `json:"newsAt"` // when the news it is based on was fetched (unix)
}

type Topic struct {
	Topic string `json:"topic"`
	Items []Item `json:"items"`
}

type Item struct {
	Headline string `json:"headline"`
	Summary  string `json:"summary"`
	Ref      int    `json:"ref,omitempty"`   // which feed item (1-based) it is based on
	Image    string `json:"image,omitempty"` // that item's picture
}

type Provider struct {
	Gemini *facts.Gemini
	Every  time.Duration
	// News returns the latest news payload and when it was fetched.
	News    func() (news.News, time.Time, bool)
	History *history.Log
	Prev    func() (json.RawMessage, bool) // the last briefing (cache), for categories Gemini skips
	Log     *slog.Logger

	lastKey string
	last    *Briefing
}

func (p *Provider) ID() string              { return "briefing" }
func (p *Provider) Interval() time.Duration { return p.Every }
func (p *Provider) Timeout() time.Duration  { return 4 * time.Minute }
func (p *Provider) CacheKey() string        { return "v5" }

func (p *Provider) Fetch(ctx context.Context) (any, error) {
	n, at, ok := p.News()
	if !ok || len(n.Topics) == 0 {
		return nil, errors.New("no news yet")
	}
	if p.last == nil && p.Prev != nil { // after a restart: start from the cached briefing
		if raw, ok := p.Prev(); ok {
			var b Briefing
			if json.Unmarshal(raw, &b) == nil && len(b.Topics) > 0 {
				p.last = &b
			}
		}
	}
	input := Input(n)
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(input)))
	if key == p.lastKey && p.last != nil {
		return *p.last, nil // same headlines as last time: no need to ask again
	}
	prompt := `You write the "Today" news briefing for a home wall display, read at a glance.
Below are current news items grouped by topic ([number] headline | source | snippet).
Write:
- "overview": one English sentence (max 140 characters) on the most important thing happening today.
- "topics": one entry per topic below, in the same order and with exactly the same topic name.
  For each, give exactly 5 stories: the 5 most important or interesting ones (merge duplicates of the
  same story; give fewer only if the topic has fewer than 5 different stories).
  Each story has:
  - "headline": a clear, neutral headline, max 60 characters, no clickbait (rewrite vague or teaser headlines).
  - "summary": one plain sentence, max 120 characters, saying what happened and why it matters.
  - "ref": the [number] of the item the story is mainly based on.
  Topics marked [Turkish] are written in Turkish; all others in English (translate if needed).
Use ONLY the information given below; never add facts, numbers or names that are not in it.
No emojis.

` + input
	item := map[string]any{
		"type": "OBJECT",
		"properties": map[string]any{
			"headline": map[string]string{"type": "STRING"},
			"summary":  map[string]string{"type": "STRING"},
			"ref":      map[string]string{"type": "INTEGER"},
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
	// Asked all at once, Gemini covers only a few of the 17 categories:
	// ask in groups of 4 and put the answers together.
	var b Briefing
	var firstErr error
	head := prompt[:len(prompt)-len(input)]
	for start := 0; start < len(n.Topics); start += 4 {
		part := news.News{Topics: n.Topics[start:min(start+4, len(n.Topics))]}
		in := Input(part)
		if strings.TrimSpace(in) == "" {
			continue
		}
		if start > 0 {
			sleepCtx(ctx, 3*time.Second) // gentle on Gemini's per-minute limit
		}
		var got Briefing
		err := p.Gemini.JSON(ctx, head+in, schema, 0.3, &got)
		if err != nil { // one retry after a pause (rate limits, a busy model)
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
		b.Topics = append(b.Topics, got.Topics...)
	}
	if len(b.Topics) == 0 && firstErr != nil {
		return nil, firstErr
	}
	kept := b.Topics[:0]
	for _, t := range b.Topics {
		t.Topic = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(t.Topic), "[Turkish]"))
		if len(t.Items) > 5 {
			t.Items = t.Items[:5]
		}
		// The picture of the feed item each story is based on.
		for _, src := range n.Topics {
			if strings.EqualFold(src.Name, t.Topic) {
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
	p.lastKey, p.last = key, &b
	now := time.Now()
	p.History.Add(now, "briefing", "overview", "", b.Overview)
	for _, t := range b.Topics {
		for _, it := range t.Items {
			p.History.Add(now, "briefing", t.Topic, it.Headline, it.Summary)
		}
	}
	return b, nil
}

// Input renders the news for the prompt: newest items per topic, short.
func Input(n news.News) string {
	var sb strings.Builder
	for _, t := range n.Topics {
		if len(t.Items) == 0 {
			continue
		}
		mark := ""
		if t.Lang == "tr" {
			mark = " [Turkish]"
		}
		fmt.Fprintf(&sb, "## %s%s\n", t.Name, mark)
		for i, it := range t.Items {
			if i == 10 {
				break
			}
			line := fmt.Sprintf("[%d] %s | %s", i+1, it.Title, it.Source)
			if it.Snippet != "" {
				line += " | " + it.Snippet
			}
			sb.WriteString("- " + line + "\n")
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
