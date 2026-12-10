// Package quiz asks Gemini for one multiple-choice question a day.
package quiz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"pidesk/internal/history"
	"pidesk/internal/providers/facts"
)

type Quiz struct {
	Day      string   `json:"day"` // YYYY-MM-DD, local
	Topic    string   `json:"topic"`
	Question string   `json:"question"`
	Options  []string `json:"options"`
	Answer   int      `json:"answer"` // index into Options
	Explain  string   `json:"explain"`
}

var Topics = []string{"geography", "history", "science", "space", "animals", "movies and TV", "music",
	"sports", "food", "language and words", "art", "inventions", "Türkiye", "the United States", "human body"}

type Provider struct {
	Gemini   *facts.Gemini
	Location *time.Location
	History  *history.Log
	Prev     func() (json.RawMessage, bool) // the last question shown (kept across restarts)
	last     *Quiz
}

func (p *Provider) ID() string              { return "quiz" }
func (p *Provider) Interval() time.Duration { return 30 * time.Minute } // to notice a new day
func (p *Provider) Timeout() time.Duration  { return 3 * time.Minute }
func (p *Provider) CacheKey() string        { return "v1" }
func (p *Provider) today() string           { return time.Now().In(p.Location).Format("2006-01-02") }

func (p *Provider) Fetch(ctx context.Context) (any, error) {
	day := p.today()
	if p.last == nil && p.Prev != nil {
		if raw, ok := p.Prev(); ok {
			var q Quiz
			if json.Unmarshal(raw, &q) == nil && q.Question != "" {
				p.last = &q
			}
		}
	}
	if p.last != nil && p.last.Day == day {
		return *p.last, nil
	}
	topic := Topics[rand.IntN(len(Topics))]
	prompt := fmt.Sprintf(`Write one multiple-choice trivia question about %s for a home display's "Quiz of the day".
Rules: medium difficulty, fun for a general adult audience, the answer must be a well-established, verifiable fact
(no myths, no trick questions, nothing that changes over time). Plain English, no emojis.
Question: at most 110 characters. Exactly 4 options, each at most 28 characters, only one correct.
"answer" is the 0-based index of the correct option. "explain": one short sentence (at most 120 characters) with the answer's background.`, topic)
	if p.last != nil {
		prompt += "\nDo not ask this again: " + p.last.Question
	}
	schema := map[string]any{
		"type": "OBJECT",
		"properties": map[string]any{
			"question": map[string]string{"type": "STRING"},
			"options":  map[string]any{"type": "ARRAY", "items": map[string]string{"type": "STRING"}},
			"answer":   map[string]string{"type": "INTEGER"},
			"explain":  map[string]string{"type": "STRING"},
		},
		"required": []string{"question", "options", "answer", "explain"},
	}
	var q Quiz
	if err := p.Gemini.JSON(ctx, prompt, schema, 0.9, &q); err != nil {
		if p.last != nil {
			return *p.last, nil // yesterday's beats nothing; try again in 30 minutes
		}
		return nil, err
	}
	if q.Question == "" || len(q.Options) != 4 || q.Answer < 0 || q.Answer > 3 {
		return nil, errors.New("gemini: malformed quiz")
	}
	// Shuffle so the right answer isn't always in the same place.
	right := q.Options[q.Answer]
	rand.Shuffle(4, func(i, j int) { q.Options[i], q.Options[j] = q.Options[j], q.Options[i] })
	for i, o := range q.Options {
		if o == right {
			q.Answer = i
		}
	}
	q.Day, q.Topic = day, topic
	p.last = &q
	if p.History != nil {
		p.History.Add(time.Now(), "quiz", topic, q.Question, right+" — "+strings.TrimSpace(q.Explain))
	}
	return q, nil
}
