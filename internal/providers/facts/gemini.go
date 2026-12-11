package facts

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// Gemini asks Google's Gemini API (free tier is plenty: a few calls a day)
// for one short, well-known-to-be-true fact. The key goes in a header, never
// in a URL, so it cannot leak into error messages or logs.
type Gemini struct {
	Key    string
	Model  string // "" or "auto" = pick the newest Flash model offered
	Client *http.Client
	Topics []string

	mu       sync.Mutex
	resolved []string
	resting  map[string]time.Time // model → no requests until then (free quota used up)
}

// ErrQuota: every model's free quota is used up for now. Nothing is sent
// until it resets, so a busy display can't keep hammering (or paying).
var ErrQuota = errors.New("gemini: free quota used up for now")

// restUntil: a per-minute limit clears within a minute; a daily one at
// midnight Pacific time, when Google resets the free tier.
func restUntil(msg string, now time.Time) time.Time {
	if strings.Contains(msg, "PerDay") || strings.Contains(strings.ToLower(msg), "per day") {
		pt, err := time.LoadLocation("America/Los_Angeles")
		if err != nil {
			return now.Add(6 * time.Hour)
		}
		t := now.In(pt)
		return time.Date(t.Year(), t.Month(), t.Day()+1, 0, 5, 0, 0, pt)
	}
	return now.Add(70 * time.Second)
}

var GeminiBase = "https://generativelanguage.googleapis.com/v1beta"

var DefaultTopics = []string{
	"cinema", "film history", "world history", "geography", "science",
	"space", "nature", "architecture", "inventions", "language",
}

func (g *Gemini) do(ctx context.Context, method, path string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, GeminiBase+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("x-goog-api-key", g.Key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := g.Client.Do(req)
	if err != nil {
		return errors.New("cannot reach Gemini")
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != 200 {
		var e struct {
			Error struct {
				Status  string `json:"status"`
				Message string `json:"message"`
			} `json:"error"`
		}
		json.Unmarshal(data, &e)
		msg := e.Error.Status
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		if msg == "RESOURCE_EXHAUSTED" || resp.StatusCode == 429 {
			return &quotaErr{detail: e.Error.Message}
		}
		return fmt.Errorf("gemini: %s", msg)
	}
	return json.Unmarshal(data, out)
}

// models returns the models to try, in order: the configured one, or the fast
// "flash-latest" alias (careful, ~1 min), then "flash-lite-latest" (fast),
// then the newest stable Flash model as a last resort.
func (g *Gemini) models(ctx context.Context) ([]string, error) {
	if g.Model != "" && g.Model != "auto" {
		return []string{strings.TrimPrefix(g.Model, "models/")}, nil
	}
	g.mu.Lock()
	m := g.resolved
	g.mu.Unlock()
	if m != nil {
		return m, nil
	}
	var list struct {
		Models []struct {
			Name    string   `json:"name"`
			Methods []string `json:"supportedGenerationMethods"`
		} `json:"models"`
	}
	if err := g.do(ctx, "GET", "/models?pageSize=200", nil, &list); err != nil {
		return nil, err
	}
	var names []string
	for _, x := range list.Models {
		n := strings.TrimPrefix(x.Name, "models/")
		for _, meth := range x.Methods {
			if meth == "generateContent" && strings.Contains(n, "flash") {
				names = append(names, n)
				break
			}
		}
	}
	m = PickModels(names)
	if len(m) == 0 {
		return nil, errors.New("gemini: no Flash model available")
	}
	g.mu.Lock()
	g.resolved = m
	g.mu.Unlock()
	return m, nil
}

// PickModels orders the usable models: flash alias, lite alias, then the
// newest stable plain Flash model.
func PickModels(names []string) []string {
	var out, stable []string
	has := map[string]bool{}
	for _, n := range names {
		has[n] = true
	}
	// Background jobs: quality over speed (flash takes ~1 min, lite ~1 s but
	// gets facts wrong more often), lite only if flash is unavailable.
	for _, alias := range []string{"gemini-flash-latest", "gemini-flash-lite-latest"} {
		if has[alias] {
			out = append(out, alias)
		}
	}
	for _, n := range names {
		bad := false
		for _, w := range []string{"preview", "exp", "image", "tts", "audio", "live", "thinking", "lite", "8b", "latest"} {
			bad = bad || strings.Contains(n, w)
		}
		if !bad && strings.HasPrefix(n, "gemini-") {
			stable = append(stable, n)
		}
	}
	sort.Slice(stable, func(i, j int) bool { return versionLess(stable[j], stable[i]) })
	if len(stable) > 0 {
		out = append(out, stable[0])
	}
	return out
}

// versionLess compares "gemini-3.6-flash" style names by their version number.
func versionLess(a, b string) bool {
	va, vb := version(a), version(b)
	for i := 0; i < len(va) && i < len(vb); i++ {
		if va[i] != vb[i] {
			return va[i] < vb[i]
		}
	}
	if len(va) != len(vb) {
		return len(va) < len(vb)
	}
	return a < b
}

func version(n string) []int {
	parts := strings.Split(n, "-")
	if len(parts) < 2 {
		return nil
	}
	var v []int
	for _, x := range strings.Split(parts[1], ".") {
		k := 0
		for _, c := range x {
			if c < '0' || c > '9' {
				break
			}
			k = k*10 + int(c-'0')
		}
		v = append(v, k)
	}
	return v
}

// JSON sends a prompt and decodes the JSON answer (shaped by schema) into
// out, trying each model in turn.
func (g *Gemini) JSON(ctx context.Context, prompt string, schema map[string]any, temperature float64, out any) error {
	models, err := g.models(ctx)
	if err != nil {
		return err
	}
	body := map[string]any{
		"contents": []any{map[string]any{"parts": []any{map[string]string{"text": prompt}}}},
		"generationConfig": map[string]any{
			"temperature":      temperature,
			"responseMimeType": "application/json",
			"responseSchema":   schema,
		},
	}
	var resp struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	now := time.Now()
	sent := false
	for _, model := range models {
		g.mu.Lock()
		resting := now.Before(g.resting[model])
		g.mu.Unlock()
		if resting {
			continue // its quota is used up: don't even ask
		}
		sent = true
		if err = g.do(ctx, "POST", "/models/"+model+":generateContent", body, &resp); err == nil {
			break
		}
		var q *quotaErr
		if errors.As(err, &q) {
			g.mu.Lock()
			if g.resting == nil {
				g.resting = map[string]time.Time{}
			}
			g.resting[model] = restUntil(q.detail, now)
			g.mu.Unlock()
			err = ErrQuota
			continue // the next model has its own quota
		}
		if strings.Contains(err.Error(), "NOT_FOUND") {
			g.mu.Lock()
			g.resolved = nil // a model was retired: list again next time
			g.mu.Unlock()
		}
	}
	if !sent {
		return ErrQuota
	}
	if err != nil {
		return err
	}
	if len(resp.Candidates) == 0 || len(resp.Candidates[0].Content.Parts) == 0 {
		return errors.New("gemini: empty answer")
	}
	if err := json.Unmarshal([]byte(resp.Candidates[0].Content.Parts[0].Text), out); err != nil {
		return errors.New("gemini: unreadable answer")
	}
	return nil
}

// Fact asks for one fact on a random topic, avoiding recent titles.
func (g *Gemini) Fact(ctx context.Context, avoid []string) (*AIFact, error) {
	topics := g.Topics
	if len(topics) == 0 {
		topics = DefaultTopics
	}
	topic := topics[rand.IntN(len(topics))]
	prompt := fmt.Sprintf(`Give one surprising but well-documented fact about %s for a "Did you know?" card on a home display.
Rules: it must be true and widely verifiable, interesting to a general audience. Avoid popular myths
and legends that are often repeated but false (for example, audiences fleeing the Lumiere train film);
if unsure about a detail, choose a different, well-established fact. No "some say",
plain English, no emojis. Title: at most 6 words. Fact: one or two sentences, at most 230 characters.`, topic)
	if len(avoid) > 0 {
		prompt += "\nDo not repeat any of these recent items: " + strings.Join(avoid, "; ")
	}
	schema := map[string]any{
		"type": "OBJECT",
		"properties": map[string]any{
			"title": map[string]string{"type": "STRING"},
			"fact":  map[string]string{"type": "STRING"},
		},
		"required": []string{"title", "fact"},
	}
	var f struct {
		Title string `json:"title"`
		Fact  string `json:"fact"`
	}
	if err := g.JSON(ctx, prompt, schema, 1.0, &f); err != nil {
		return nil, err
	}
	if f.Fact == "" {
		return nil, errors.New("gemini: empty answer")
	}
	return &AIFact{Topic: topic, Title: strings.TrimSpace(f.Title), Text: strings.TrimSpace(f.Fact)}, nil
}

// PlaceFact asks for one short, well-documented fact about a place.
func (g *Gemini) PlaceFact(ctx context.Context, place string) (string, error) {
	prompt := fmt.Sprintf(`Give one interesting, well-documented fact about %s for a small card on a home display.
It must be true and verifiable, not a myth, and not just its capital, nickname, population or statehood year.
One sentence, plain English, at most 110 characters, no emojis.`, place)
	schema := map[string]any{
		"type":       "OBJECT",
		"properties": map[string]any{"fact": map[string]string{"type": "STRING"}},
		"required":   []string{"fact"},
	}
	var f struct {
		Fact string `json:"fact"`
	}
	if err := g.JSON(ctx, prompt, schema, 0.9, &f); err != nil {
		return "", err
	}
	if f.Fact == "" {
		return "", errors.New("gemini: empty answer")
	}
	return strings.TrimSpace(f.Fact), nil
}

type quotaErr struct{ detail string }

func (e *quotaErr) Error() string { return "gemini: RESOURCE_EXHAUSTED" }
