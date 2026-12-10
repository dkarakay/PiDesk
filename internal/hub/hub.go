// Package hub runs data providers on a schedule, keeps the last good result
// of each (in memory and on disk, so the screen has data after a reboot
// without network), and fans updates out to subscribers (the SSE stream).
package hub

import (
	"context"
	"encoding/json"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Provider is one integration: weather, calendar, news, photos…
type Provider interface {
	ID() string
	Interval() time.Duration
	Fetch(ctx context.Context) (any, error)
}

// Keyed is optionally implemented by providers whose settings change what
// they fetch (e.g. the list of calendars). A cached result made with a
// different key is thrown away instead of being shown after a restart.
type Keyed interface {
	CacheKey() string
}

// Timeouter is optionally implemented by providers that need longer than
// the default 20 s per fetch (e.g. an AI request).
type Timeouter interface {
	Timeout() time.Duration
}

// Envelope is what the screen receives for each provider.
type Envelope struct {
	Data      json.RawMessage `json:"data,omitempty"`
	FetchedAt time.Time       `json:"fetchedAt,omitzero"`
	Stale     bool            `json:"stale"`
	Error     string          `json:"error,omitempty"`
	Key       string          `json:"-"` // provider settings the data was made with
}

// cacheFile is the on-disk form (it keeps the key, which the screen never sees).
type cacheFile struct {
	Envelope
	Key string `json:"key,omitempty"`
}

func keyOf(p Provider) string {
	if k, ok := p.(Keyed); ok {
		return k.CacheKey()
	}
	return ""
}

// Update is one provider's new envelope.
type Update struct {
	ID       string   `json:"id"`
	Envelope Envelope `json:"envelope"`
}

type Hub struct {
	providers []Provider
	stateDir  string
	log       *slog.Logger

	mu    sync.RWMutex
	state map[string]Envelope
	subs  map[chan Update]struct{}
	kick  map[string]chan struct{} // "fetch now" signal per provider

	lastRefresh time.Time
}

func New(stateDir string, log *slog.Logger, providers ...Provider) *Hub {
	h := &Hub{
		providers: providers,
		stateDir:  stateDir,
		log:       log,
		state:     map[string]Envelope{},
		subs:      map[chan Update]struct{}{},
		kick:      map[string]chan struct{}{},
	}
	for _, p := range providers {
		h.kick[p.ID()] = make(chan struct{}, 1)
	}
	h.loadCache()
	return h
}

// Run starts every provider's loop and blocks until ctx is cancelled.
func (h *Hub) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, p := range h.providers {
		wg.Add(1)
		go func() { defer wg.Done(); h.loop(ctx, p) }()
	}
	wg.Wait()
}

func (h *Hub) loop(ctx context.Context, p Provider) {
	const minBackoff, maxBackoff = 15 * time.Second, 10 * time.Minute
	backoff := minBackoff

	// Skip the first fetch if the cached copy is still fresh (fast restarts).
	wait := time.Duration(0)
	if env, ok := h.get(p.ID()); ok && env.Error == "" && time.Since(env.FetchedAt) < p.Interval() {
		wait = p.Interval() - time.Since(env.FetchedAt)
	}

	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		case <-h.kick[p.ID()]:
			backoff = minBackoff
		}

		limit := 20 * time.Second
		if t, ok := p.(Timeouter); ok {
			limit = t.Timeout()
		}
		fctx, cancel := context.WithTimeout(ctx, limit)
		data, err := p.Fetch(fctx)
		cancel()
		if ctx.Err() != nil {
			return
		}

		if err != nil {
			h.log.Warn("fetch failed", "provider", p.ID(), "err", err, "retry_in", backoff)
			h.markFailed(p, err)
			wait = backoff
			backoff = min(backoff*2, maxBackoff)
			continue
		}

		raw, err := json.Marshal(data)
		if err != nil {
			h.log.Error("encode failed", "provider", p.ID(), "err", err)
			wait = p.Interval()
			continue
		}
		h.publish(p.ID(), Envelope{Data: raw, FetchedAt: time.Now(), Key: keyOf(p)})
		h.saveCache(p.ID())
		backoff = minBackoff
		// ±5 % jitter so providers don't all hit the network at once.
		wait = p.Interval() + time.Duration((rand.Float64()-0.5)*0.1*float64(p.Interval()))
	}
}

// markFailed keeps the last good data but flags it, so the screen can show
// a "stale" hint instead of going blank.
func (h *Hub) markFailed(p Provider, err error) {
	env, _ := h.get(p.ID())
	env.Error = err.Error()
	env.Stale = env.FetchedAt.IsZero() || time.Since(env.FetchedAt) > 2*p.Interval()
	h.publish(p.ID(), env)
}

func (h *Hub) get(id string) (Envelope, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	e, ok := h.state[id]
	return e, ok
}

func (h *Hub) publish(id string, env Envelope) {
	h.mu.Lock()
	h.state[id] = env
	u := Update{ID: id, Envelope: env}
	for ch := range h.subs {
		select {
		case ch <- u:
		default: // slow subscriber: drop; it gets the full snapshot on reconnect
		}
	}
	h.mu.Unlock()
}

// Refresh asks every provider to fetch now. Calls closer together than
// minGap are ignored (returns false) so a tapping finger can't hammer APIs.
func (h *Hub) Refresh(minGap time.Duration) bool {
	h.mu.Lock()
	if time.Since(h.lastRefresh) < minGap {
		h.mu.Unlock()
		return false
	}
	h.lastRefresh = time.Now()
	h.mu.Unlock()
	for _, ch := range h.kick {
		select {
		case ch <- struct{}{}:
		default: // already pending
		}
	}
	return true
}

// Snapshot returns every provider's current envelope, with staleness
// recomputed against the current time.
func (h *Hub) Snapshot() map[string]Envelope {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make(map[string]Envelope, len(h.state))
	for _, p := range h.providers {
		if env, ok := h.state[p.ID()]; ok {
			if !env.FetchedAt.IsZero() && time.Since(env.FetchedAt) > 2*p.Interval() {
				env.Stale = true
			}
			out[p.ID()] = env
		}
	}
	return out
}

// Subscribe returns a channel of updates and a function to stop.
func (h *Hub) Subscribe() (<-chan Update, func()) {
	ch := make(chan Update, 16)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs, ch)
		h.mu.Unlock()
	}
}

// --- disk cache -----------------------------------------------------------

func (h *Hub) cachePath(id string) string { return filepath.Join(h.stateDir, id+".json") }

func (h *Hub) loadCache() {
	if h.stateDir == "" {
		return
	}
	for _, p := range h.providers {
		b, err := os.ReadFile(h.cachePath(p.ID()))
		if err != nil {
			continue
		}
		var cf cacheFile
		if json.Unmarshal(b, &cf) != nil || len(cf.Data) == 0 {
			continue
		}
		if cf.Key != keyOf(p) {
			h.log.Info("cache dropped: settings changed", "provider", p.ID())
			continue
		}
		cf.Envelope.Error = ""
		cf.Envelope.Key = cf.Key
		h.state[p.ID()] = cf.Envelope
	}
}

func (h *Hub) saveCache(id string) {
	if h.stateDir == "" {
		return
	}
	env, _ := h.get(id)
	b, err := json.Marshal(cacheFile{Envelope: env, Key: env.Key})
	if err != nil {
		return
	}
	if err := os.MkdirAll(h.stateDir, 0o755); err != nil {
		h.log.Warn("cache dir", "err", err)
		return
	}
	tmp := h.cachePath(id) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		h.log.Warn("cache write", "err", err)
		return
	}
	if err := os.Rename(tmp, h.cachePath(id)); err != nil {
		h.log.Warn("cache rename", "err", err)
	}
}

// RefreshOne asks one provider to fetch now (after a change made from the
// screen, such as ticking off a task).
func (h *Hub) RefreshOne(id string) {
	if ch, ok := h.kick[id]; ok {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
