package display

import (
	"io"
	"log/slog"
	"testing"
	"time"
)

var phx, _ = time.LoadLocation("America/Phoenix")

func TestSunTimesTucson(t *testing.T) {
	// Open-Meteo gave 07:13 / 17:19 for Tucson on 2026-12-09.
	rise, set, ok := SunTimes(time.Date(2026, 12, 9, 12, 0, 0, 0, phx), 32.2226, -110.9747, phx)
	if !ok {
		t.Fatal("no sun times")
	}
	if d := rise.Sub(time.Date(2026, 12, 9, 7, 13, 0, 0, phx)); d < -3*time.Minute || d > 3*time.Minute {
		t.Errorf("sunrise %s", rise.Format("15:04"))
	}
	if d := set.Sub(time.Date(2026, 12, 9, 17, 19, 0, 0, phx)); d < -3*time.Minute || d > 3*time.Minute {
		t.Errorf("sunset %s", set.Format("15:04"))
	}
}

func ctl() *Controller {
	return &Controller{cfg: Config{
		DayPercent: 100, NightPercent: 30, OffEnabled: true,
		OffFrom: Clock{23, 30}, OffUntil: Clock{6, 30}, WakeFor: 3 * time.Minute,
		Lat: 32.2226, Lon: -110.9747, Location: phx,
	}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func TestDecide(t *testing.T) {
	c := ctl()
	at := func(h, m int) time.Time { return time.Date(2026, 12, 9, h, m, 0, 0, phx) }
	cases := []struct {
		t    time.Time
		mode Mode
		br   int
	}{
		{at(12, 0), Day, 100},
		{at(18, 0), Night, 30},  // after sunset
		{at(23, 29), Night, 30}, // just before the off window
		{at(23, 30), Off, 0},
		{at(3, 0), Off, 0},
		{at(6, 30), Night, 30}, // window over, sun not up yet
		{at(7, 30), Day, 100},
	}
	for _, tc := range cases {
		st := c.Decide(tc.t, time.Time{})
		if st.Mode != tc.mode || st.Brightness != tc.br {
			t.Errorf("%s: got %s %d%%, want %s %d%%", tc.t.Format("15:04"), st.Mode, st.Brightness, tc.mode, tc.br)
		}
	}
	// Morning: light theme but dimmed until 09:00.
	c.cfg.MorningUntil = Clock{9, 0}
	for _, tc := range []struct {
		h, m, br int
	}{{7, 30, 50}, {8, 59, 50}, {9, 0, 100}} {
		if st := c.Decide(at(tc.h, tc.m), time.Time{}); st.Mode != Day || st.Brightness != tc.br {
			t.Errorf("%02d:%02d morning: got %s %d%%, want day %d%%", tc.h, tc.m, st.Mode, st.Brightness, tc.br)
		}
	}
	// A set morning brightness, also before sunrise (dark theme), never above the day's.
	c.cfg.MorningPercent = 8
	if st := c.Decide(at(6, 45), time.Time{}); st.Mode != Night || st.Brightness != 8 {
		t.Errorf("06:45: %s %d%%", st.Mode, st.Brightness)
	}
	if st := c.Decide(at(8, 0), time.Time{}); st.Brightness != 8 || !st.Morning {
		t.Errorf("08:00: %d%%", st.Brightness)
	}
	c.cfg.MorningPercent, c.cfg.MorningUntil = 0, Clock{}
	// Evening never brighter than the day.
	c.cfg.DayPercent, c.cfg.NightPercent = 10, evening(10)
	if st := c.Decide(at(18, 0), time.Time{}); st.Brightness != 10 {
		t.Errorf("evening with a dim day: %d%%", st.Brightness)
	}
	c.cfg.DayPercent, c.cfg.NightPercent = 100, 30
	// Touch at 03:00 wakes it for 3 minutes.
	st := c.Decide(at(3, 1), at(3, 3))
	if st.Mode != Night || !st.Awake || st.Brightness != 30 {
		t.Errorf("woken: %+v", st)
	}
	if st := c.Decide(at(3, 4), at(3, 3)); st.Mode != Off {
		t.Errorf("after wake period: %+v", st)
	}
	// With the night clock on, the off window shows the dim clock instead.
	c.cfg.ClockPercent = 5
	if st := c.Decide(at(3, 0), time.Time{}); st.Mode != NightClock || st.Brightness != 5 {
		t.Errorf("night clock: %+v", st)
	}
	if st := c.Decide(at(3, 1), at(3, 3)); st.Mode != Night || !st.Awake {
		t.Errorf("woken from night clock: %+v", st)
	}
}

func TestParseClock(t *testing.T) {
	if c, err := ParseClock("23:30"); err != nil || c != (Clock{23, 30}) {
		t.Fatal(c, err)
	}
	for _, bad := range []string{"24:00", "7", "ab:cd", "12:60"} {
		if _, err := ParseClock(bad); err == nil {
			t.Errorf("%q should fail", bad)
		}
	}
}

func TestManualSleep(t *testing.T) {
	c := ctl()
	c.subs = map[chan State]struct{}{}
	c.poke = make(chan struct{}, 1)
	now := time.Date(2026, 12, 9, 20, 0, 0, 0, phx) // evening: night mode
	c.now = func() time.Time { return now }
	c.step(t.Context())
	if c.State().Mode != Night {
		t.Fatalf("evening: %+v", c.State())
	}
	c.Sleep()
	c.step(t.Context())
	if st := c.State(); st.Mode != Off || !st.Manual {
		t.Fatalf("after Sleep: %+v", st)
	}
	// Stays off through the night…
	now = time.Date(2026, 12, 10, 3, 0, 0, 0, phx)
	c.step(t.Context())
	if c.State().Mode != Off {
		t.Fatalf("night: %+v", c.State())
	}
	// …and sunrise turns it back on by itself.
	now = time.Date(2026, 12, 10, 8, 0, 0, 0, phx)
	c.step(t.Context())
	if st := c.State(); st.Mode != Day || st.Manual {
		t.Fatalf("after sunrise: %+v", st)
	}
	// A touch ends it too.
	c.Sleep()
	c.step(t.Context())
	c.Wake()
	c.step(t.Context())
	if c.State().Mode != Day {
		t.Fatalf("after Wake: %+v", c.State())
	}
}

func TestAwayUntilHome(t *testing.T) {
	c := ctl()
	c.subs = map[chan State]struct{}{}
	c.poke = make(chan struct{}, 1)
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, phx)
	c.now = func() time.Time { return now }
	c.Away()
	c.step(t.Context())
	if st := c.State(); st.Mode != Off || !st.Away {
		t.Fatalf("away: %+v", st)
	}
	now = now.Add(24 * time.Hour) // a night and a sunrise later: still away
	c.step(t.Context())
	if st := c.State(); st.Mode != Off {
		t.Fatalf("away must survive sunrise: %+v", st)
	}
	c.Home()
	c.step(t.Context())
	if st := c.State(); st.Mode == Off || st.Away {
		t.Fatalf("home: %+v", st)
	}
}

func TestNightNowAndAwayClock(t *testing.T) {
	c := ctl()
	c.cfg.ClockPercent = 5
	c.subs = map[chan State]struct{}{}
	c.poke = make(chan struct{}, 1)
	now := time.Date(2026, 12, 9, 21, 0, 0, 0, phx)
	c.now = func() time.Time { return now }
	c.NightNow() // going to bed early
	c.step(t.Context())
	if st := c.State(); st.Mode != NightClock {
		t.Fatalf("night now: %+v", st)
	}
	c.Away() // the phone drops off the Wi-Fi at night: the clock stays
	c.step(t.Context())
	if st := c.State(); st.Mode != NightClock {
		t.Fatalf("away at night: %+v", st)
	}
	now = time.Date(2026, 12, 10, 12, 0, 0, 0, phx) // next day, still away: off
	c.step(t.Context())
	if st := c.State(); st.Mode != Off || !st.Away {
		t.Fatalf("away by day: %+v", st)
	}
}

func TestNightNowToggles(t *testing.T) {
	c := ctl()
	c.cfg.ClockPercent = 5
	c.poke = make(chan struct{}, 1)
	now := time.Date(2026, 12, 9, 21, 0, 0, 0, phx)
	c.now = func() time.Time { return now }
	c.NightNow()
	if st := c.Decide(now, time.Time{}); st.Mode != NightClock || !st.NightNow {
		t.Fatalf("on: %+v", st)
	}
	c.NightNow()
	if st := c.Decide(now, time.Time{}); st.Mode == NightClock || st.NightNow {
		t.Fatalf("off: %+v", st)
	}
}
