package hub

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

type fake struct {
	calls atomic.Int32
	fail  atomic.Bool
}

func (f *fake) ID() string              { return "fake" }
func (f *fake) Interval() time.Duration { return time.Hour }
func (f *fake) Fetch(context.Context) (any, error) {
	n := f.calls.Add(1)
	if f.fail.Load() {
		return nil, errors.New("down")
	}
	return map[string]int32{"n": n}, nil
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met in time")
}

func TestRefreshFetchesNowAndIsRateLimited(t *testing.T) {
	f := &fake{}
	h := New("", slog.New(slog.NewTextHandler(io.Discard, nil)), f)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go h.Run(ctx)

	waitFor(t, func() bool { return f.calls.Load() == 1 }) // initial fetch
	if !h.Refresh(time.Minute) {
		t.Fatal("first refresh should start")
	}
	waitFor(t, func() bool { return f.calls.Load() == 2 })
	if h.Refresh(time.Minute) {
		t.Fatal("second refresh within the gap should be ignored")
	}
}

func TestFailureKeepsLastGoodData(t *testing.T) {
	f := &fake{}
	h := New("", slog.New(slog.NewTextHandler(io.Discard, nil)), f)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go h.Run(ctx)
	waitFor(t, func() bool { return len(h.Snapshot()["fake"].Data) > 0 })

	f.fail.Store(true)
	h.Refresh(0)
	waitFor(t, func() bool { return h.Snapshot()["fake"].Error != "" })
	env := h.Snapshot()["fake"]
	if string(env.Data) != `{"n":1}` {
		t.Fatalf("last good data lost: %s", env.Data)
	}
}

type keyed struct {
	fake
	key string
}

func (k *keyed) CacheKey() string { return k.key }

func TestCacheDroppedWhenSettingsChange(t *testing.T) {
	dir := t.TempDir()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	p1 := &keyed{key: "one-calendar"}
	h1 := New(dir, log, p1)
	ctx, cancel := context.WithCancel(context.Background())
	go h1.Run(ctx)
	waitFor(t, func() bool { return len(h1.Snapshot()["fake"].Data) > 0 })
	cancel()

	if _, ok := New(dir, log, &keyed{key: "one-calendar"}).Snapshot()["fake"]; !ok {
		t.Fatal("same settings: cache should be loaded")
	}
	if _, ok := New(dir, log, &keyed{key: "two-calendars"}).Snapshot()["fake"]; ok {
		t.Fatal("changed settings: cache should be dropped")
	}
}
