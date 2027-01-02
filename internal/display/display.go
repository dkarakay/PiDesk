// Package display controls the panel backlight on a schedule:
// day brightness from sunrise to sunset, a dimmer evening level, and the
// backlight fully off during the night window. A touch at night wakes the
// screen for a few minutes.
package display

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Mode string

const (
	Day        Mode = "day"   // full brightness, light theme
	Night      Mode = "night" // dimmed, dark theme
	Off        Mode = "off"   // backlight off
	NightClock Mode = "clock" // night: only a big, very dim clock
)

// State is what the page receives.
type State struct {
	Mode       Mode         `json:"mode"`
	Awake      bool         `json:"awake"`      // woken by touch during the off window
	Brightness int          `json:"brightness"` // percent actually applied
	Sunrise    int64        `json:"sunrise"`
	Sunset     int64        `json:"sunset"`
	Manual     bool         `json:"manual,omitempty"`   // off because of the button
	Away       bool         `json:"away,omitempty"`     // off because nobody is home
	Night      NightSetting `json:"night"`              // the night setting (for the ⋯ menu)
	NightNow   bool         `json:"nightNow,omitempty"` // "night mode now" is on
	Guest      bool         `json:"guest,omitempty"`    // guest mode: private pages hidden on every screen
	Morning    bool         `json:"morning,omitempty"`  // morning hours: dim, and the dark theme
}

type Config struct {
	Backlight      string // sysfs dir, e.g. /sys/class/backlight/10-0045 ("" = auto-detect)
	DayPercent     int
	NightPercent   int
	Hold           func() bool // true: keep normal brightness, no schedule (PiDesk closed, desktop in use)
	ClockPercent   int         // backlight for the night clock; 0 = screen off at night instead
	OffFrom        Clock       // start of the off window (local time)
	OffUntil       Clock
	OffEnabled     bool
	MorningUntil   Clock // dimmer from the end of the night until this time (00:00 = off)
	MorningPercent int   // the morning brightness (0 = half the day's)
	WakeFor        time.Duration
	Lat, Lon       float64
	Location       *time.Location
}

// Clock is a time of day.
type Clock struct{ H, M int }

func ParseClock(s string) (Clock, error) {
	var c Clock
	if _, err := fmt.Sscanf(s, "%d:%d", &c.H, &c.M); err != nil || c.H < 0 || c.H > 23 || c.M < 0 || c.M > 59 {
		return c, fmt.Errorf("time %q: want HH:MM", s)
	}
	return c, nil
}

func (c Clock) minutes() int { return c.H*60 + c.M }

func (c Clock) String() string { return fmt.Sprintf("%02d:%02d", c.H, c.M) }

// Night is the night setting the ⋯ menu changes: the hours, and whether
// they show the dim clock or turn the screen off. From == Until: never.
type NightSetting struct {
	From       string `json:"from"`
	Until      string `json:"until"`
	Clock      bool   `json:"clock"`
	Brightness int    `json:"brightness,omitempty"` // daytime %, from the ⋯ menu (evening: half of it)
	// ClockBrightness is the night clock's %, from ⋯ → Display → Night brightness.
	ClockBrightness int `json:"clockBrightness,omitempty"`
	// MorningBrightness: % from the end of the night until MorningUntil (⋯ → Display → Morning).
	MorningBrightness int    `json:"morningBrightness,omitempty"`
	MorningUntil      string `json:"morningUntil,omitempty"` // shown in the menu; set in config.toml
}

// Night returns the current night setting.
func (c *Controller) Night() NightSetting {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.nightLocked()
}

func (c *Controller) nightLocked() NightSetting {
	n := NightSetting{From: c.cfg.OffFrom.String(), Until: c.cfg.OffUntil.String(), Clock: c.cfg.ClockPercent > 0, Brightness: c.cfg.DayPercent, ClockBrightness: c.clockPercent,
		MorningBrightness: c.morningPercent(), MorningUntil: c.cfg.MorningUntil.String()}
	if !c.cfg.OffEnabled {
		n.Until = n.From
	}
	return n
}

// NightNow switches "night mode now" on (until the usual morning time) or,
// when it is already on, off again.
func (c *Controller) NightNow() {
	c.mu.Lock()
	now := c.now().In(c.cfg.Location)
	if now.Before(c.nightTill) {
		c.nightTill = time.Time{}
		c.mu.Unlock()
		select {
		case c.poke <- struct{}{}:
		default:
		}
		return
	}
	y, m, d := now.Date()
	until := time.Date(y, m, d, c.cfg.OffUntil.H, c.cfg.OffUntil.M, 0, 0, c.cfg.Location)
	if !until.After(now) {
		until = until.AddDate(0, 0, 1)
	}
	c.nightTill, c.awakeTill, c.sleeping = until, time.Time{}, false
	c.mu.Unlock()
	select {
	case c.poke <- struct{}{}:
	default:
	}
}

// SetNight changes the night hours / style right away.
func (c *Controller) SetNight(n NightSetting) error {
	from, err := ParseClock(n.From)
	if err != nil {
		return err
	}
	until, err := ParseClock(n.Until)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.cfg.OffFrom, c.cfg.OffUntil, c.cfg.OffEnabled = from, until, from != until
	c.quick = true
	if n.Brightness >= 10 && n.Brightness <= 100 {
		c.cfg.DayPercent = n.Brightness
		c.cfg.NightPercent = evening(n.Brightness)
	}
	if n.MorningBrightness >= 1 && n.MorningBrightness <= 100 {
		c.cfg.MorningPercent = n.MorningBrightness
	}
	if n.ClockBrightness >= 1 && n.ClockBrightness <= 100 {
		c.clockPercent = n.ClockBrightness
		if c.cfg.ClockPercent > 0 {
			c.cfg.ClockPercent = n.ClockBrightness
		}
	}
	if n.Clock && c.cfg.ClockPercent == 0 {
		c.cfg.ClockPercent = c.clockPercent
	} else if !n.Clock {
		c.cfg.ClockPercent = 0
	}
	c.mu.Unlock()
	select {
	case c.poke <- struct{}{}:
	default:
	}
	return nil
}

type Controller struct {
	nightTill    time.Time // "night now" from the menu: night until this morning time
	clockPercent int       // the night clock brightness to use when it is switched back on
	privateTill  time.Time // private pages (stocks) shown until then; guest mode otherwise
	cfg          Config
	log          *slog.Logger
	now          func() time.Time

	mu        sync.Mutex
	awakeTill time.Time
	sleeping  bool // turned off with the button; until a touch or sunrise
	away      bool // nobody home; until Home() or a touch
	lastAuto  Mode // mode the schedule chose at the last step
	applied   int  // last brightness percent written (-1 = unknown)
	state     State
	subs      map[chan State]struct{}
	poke      chan struct{}

	quick       bool // next change comes from a tap: no slow fade
	previewPct  int  // a brightness tried from the menu, shown briefly
	previewTill time.Time

	path  string // brightness file, "" if none (dev machine)
	maxBr int
}

func New(cfg Config, log *slog.Logger) *Controller {
	c := &Controller{cfg: cfg, log: log, now: time.Now, applied: -1,
		subs: map[chan State]struct{}{}, poke: make(chan struct{}, 1), clockPercent: cfg.ClockPercent}
	if c.clockPercent == 0 {
		c.clockPercent = 5
	}
	c.findBacklight()
	return c
}

func (c *Controller) findBacklight() {
	dir := c.cfg.Backlight
	if dir == "" {
		if m, _ := filepath.Glob("/sys/class/backlight/*"); len(m) > 0 {
			dir = m[0]
		}
	}
	if dir == "" {
		c.log.Info("display: no backlight found; brightness is simulated")
		return
	}
	b, err := os.ReadFile(filepath.Join(dir, "max_brightness"))
	if err != nil {
		c.log.Warn("display: cannot read backlight", "dir", dir, "err", err)
		return
	}
	c.maxBr, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	c.path = filepath.Join(dir, "brightness")
	c.log.Info("display: backlight", "dir", dir, "max", c.maxBr)
}

// Decide works out the mode and target brightness for time t.
func (c *Controller) Decide(t time.Time, awakeTill time.Time) State {
	loc := c.cfg.Location
	t = t.In(loc)
	rise, set, ok := SunTimes(t, c.cfg.Lat, c.cfg.Lon, loc)
	if !ok { // polar day/night: fall back to fixed hours
		y, m, d := t.Date()
		rise, set = time.Date(y, m, d, 7, 0, 0, 0, loc), time.Date(y, m, d, 18, 0, 0, 0, loc)
	}
	st := State{Sunrise: rise.Unix(), Sunset: set.Unix(), Night: c.nightLocked(), NightNow: t.Before(c.nightTill)}

	if c.cfg.OffEnabled && (inWindow(t, c.cfg.OffFrom, c.cfg.OffUntil) || t.Before(c.nightTill)) {
		if t.Before(awakeTill) {
			st.Mode, st.Awake, st.Brightness = Night, true, c.cfg.NightPercent
		} else if c.cfg.ClockPercent > 0 {
			st.Mode, st.Brightness = NightClock, c.cfg.ClockPercent
		} else {
			st.Mode, st.Brightness = Off, 0
		}
		return st
	}
	if !t.Before(rise) && t.Before(set) {
		st.Mode, st.Brightness = Day, c.cfg.DayPercent
	} else {
		st.Mode, st.Brightness = Night, min(c.cfg.NightPercent, c.cfg.DayPercent)
	}
	// Morning: from the end of the night until MorningUntil, gentler
	// (whether the sun is up yet or not).
	if m := t.Hour()*60 + t.Minute(); m < c.cfg.MorningUntil.minutes() && (!c.cfg.OffEnabled || m >= c.cfg.OffUntil.minutes() || c.cfg.OffUntil.minutes() > c.cfg.MorningUntil.minutes()) {
		st.Brightness = min(st.Brightness, c.morningPercent())
		st.Morning = true
	}
	return st
}

// morningPercent is the morning brightness: as set, else half the day's
// (at least 5%); never above the day's.
func (c *Controller) morningPercent() int {
	if c.cfg.MorningPercent > 0 {
		return min(c.cfg.MorningPercent, c.cfg.DayPercent)
	}
	return min(c.cfg.DayPercent, max(5, c.cfg.DayPercent/2))
}

// evening is the brightness after sunset for a daytime brightness: half of
// it, at least 25%, but never brighter than the day.
func evening(day int) int { return min(day, max(25, day/2)) }

// inWindow reports whether t's time of day is in [from, until), which may
// wrap past midnight (e.g. 23:30–06:30).
func inWindow(t time.Time, from, until Clock) bool {
	m := t.Hour()*60 + t.Minute()
	f, u := from.minutes(), until.minutes()
	if f == u {
		return false
	}
	if f < u {
		return m >= f && m < u
	}
	return m >= f || m < u
}

// Run re-evaluates every 20 s (and immediately when poked) until ctx ends.
func (c *Controller) Run(ctx context.Context) {
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		c.step(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-c.poke:
		}
	}
}

func (c *Controller) step(ctx context.Context) {
	c.mu.Lock()
	st := c.Decide(c.now(), c.awakeTill)
	if c.sleeping && st.Mode == Day && c.lastAuto != "" && c.lastAuto != Day {
		c.sleeping = false // sunrise ends a manual "screen off"
	}
	c.lastAuto = st.Mode
	if c.sleeping {
		st.Mode, st.Awake, st.Brightness, st.Manual = Off, false, 0, true
	}
	// PiDesk closed to use the desktop: plain, steady brightness.
	if c.cfg.Hold != nil && c.cfg.Hold() {
		st.Mode, st.Awake, st.Brightness, st.Manual = Day, false, c.cfg.DayPercent, false
		c.away = false
	}
	// Nobody home turns the screen off, but not the night clock: a phone
	// asleep on the nightstand often drops off the Wi-Fi.
	if c.away && st.Mode != NightClock {
		st.Mode, st.Awake, st.Brightness, st.Away = Off, false, 0, true
	}
	// Trying a night brightness from the menu: show it for a few seconds.
	if c.now().Before(c.previewTill) && st.Brightness > 0 {
		st.Brightness = c.previewPct
	}
	st.Guest = !c.now().Before(c.privateTill)
	from := c.applied
	quick := c.quick
	c.quick = false
	changed := st != c.state
	c.state = st
	c.mu.Unlock()

	if changed {
		c.broadcast(st)
	}
	if from != st.Brightness && quick {
		c.write(st.Brightness) // a tap in the menu: change right away
	} else if from != st.Brightness {
		c.fade(ctx, from, st.Brightness)
	}
}

// Preview shows pct on the backlight for a few seconds, then goes back.
func (c *Controller) Preview(pct int) {
	pct = max(1, min(100, pct))
	c.mu.Lock()
	c.previewPct, c.previewTill, c.quick = pct, c.now().Add(5*time.Second), true
	c.mu.Unlock()
	c.pokeNow()
	time.AfterFunc(5100*time.Millisecond, func() {
		c.mu.Lock()
		c.quick = true // back to the usual level right away too
		c.mu.Unlock()
		c.pokeNow()
	})
}

// PrivateFor is how long private pages stay visible after guest mode is
// turned off; then it comes back on by itself.
const PrivateFor = time.Hour

// SetGuest turns guest mode on or off; every open page hears it at once.
// Guest mode is the normal state: turned off, it returns after PrivateFor.
func (c *Controller) SetGuest(on bool) {
	c.mu.Lock()
	if on {
		c.privateTill = time.Time{}
	} else {
		c.privateTill = c.now().Add(PrivateFor)
	}
	c.mu.Unlock()
	c.pokeNow()
}

func (c *Controller) Guest() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.now().Before(c.privateTill)
}

func (c *Controller) pokeNow() {
	select {
	case c.poke <- struct{}{}:
	default:
	}
}

// fade moves the backlight gradually (instantly when waking from off, so a
// touch gets light right away).
func (c *Controller) fade(ctx context.Context, from, to int) {
	if from < 0 || from == 0 || to == 0 {
		c.write(to)
		return
	}
	const steps = 20
	for i := 1; i <= steps; i++ {
		c.write(from + (to-from)*i/steps)
		select {
		case <-ctx.Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (c *Controller) write(percent int) {
	c.mu.Lock()
	c.applied = percent
	c.mu.Unlock()
	if c.path == "" {
		return
	}
	v := percent * c.maxBr / 100
	if percent > 0 && v == 0 {
		v = 1
	}
	if err := os.WriteFile(c.path, []byte(strconv.Itoa(v)), 0); err != nil {
		c.log.Warn("display: write brightness", "err", err)
	}
}

// Sleep turns the backlight off now (everything keeps running) until the
// next touch, or sunrise.
func (c *Controller) Sleep() {
	c.mu.Lock()
	c.sleeping = true
	c.awakeTill = time.Time{}
	c.mu.Unlock()
	select {
	case c.poke <- struct{}{}:
	default:
	}
}

// Wake ends a manual "screen off", and turns the screen on for the wake
// period if it is in the night off window.
func (c *Controller) Wake() {
	c.mu.Lock()
	c.sleeping = false
	c.away = false
	c.awakeTill = c.now().Add(c.cfg.WakeFor)
	c.mu.Unlock()
	select {
	case c.poke <- struct{}{}:
	default:
	}
}

// Away turns the screen off until Home (or a touch): nobody is home.
func (c *Controller) Away() {
	c.mu.Lock()
	c.away = true
	c.awakeTill = time.Time{}
	c.mu.Unlock()
	select {
	case c.poke <- struct{}{}:
	default:
	}
}

// Home ends away mode; the screen comes on for the wake period (then
// follows the day/night schedule).
func (c *Controller) Home() {
	c.Wake()
}

func (c *Controller) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

func (c *Controller) Subscribe() (<-chan State, func()) {
	ch := make(chan State, 4)
	c.mu.Lock()
	c.subs[ch] = struct{}{}
	c.mu.Unlock()
	return ch, func() { c.mu.Lock(); delete(c.subs, ch); c.mu.Unlock() }
}

func (c *Controller) broadcast(st State) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for ch := range c.subs {
		select {
		case ch <- st:
		default:
		}
	}
}
