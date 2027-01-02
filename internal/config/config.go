// Package config loads PiDesk's TOML configuration.
package config

import (
	"fmt"
	"os"
	"pidesk/internal/wol"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

type Config struct {
	Listen    string   `toml:"listen"`
	Location  Location `toml:"location"`
	Units     string   `toml:"units"` // "imperial" (°F, mph) or "metric" (°C, km/h)
	Clocks    []Clock  `toml:"clocks"`
	Display   Display  `toml:"display"`
	PC        PC       `toml:"pc"`
	Presence  Presence `toml:"presence"`
	Weather   Weather  `toml:"weather"`
	Calendar  Calendar `toml:"calendar"`
	News      News     `toml:"news"`
	Photos    Photos   `toml:"photos"`
	Facts     Facts    `toml:"facts"`
	Briefing  Briefing `toml:"briefing"`
	Screens   []Screen `toml:"screens"`
	PiScreens []string `toml:"pi_screens"` // the Pi's own rotation (others stay reachable with ‹ ›); TVs use [[screens]]

	// Secrets come from a separate file (secrets.toml), never from config.toml.
	Secrets Secrets `toml:"-"`
}

type Calendar struct {
	Refresh   Duration `toml:"refresh"`
	DaysAhead int      `toml:"days_ahead"`
}

type News struct {
	Refresh  Duration    `toml:"refresh"`
	PerTopic int         `toml:"per_topic"`
	MaxAge   Duration    `toml:"max_age"`
	Topics   []NewsTopic `toml:"topics"`
}

// NewsTopic is one group of headlines. Give feed URLs, search keywords
// (Google News), or both.
type NewsTopic struct {
	Name   string   `toml:"name"`
	Feeds  []string `toml:"feeds"`
	Search []string `toml:"search"`
	Lang   string   `toml:"lang"` // "en" (default) or "tr", for searches
}

// Screen is one page in the rotation, shown for Seconds.
type Screen struct {
	Name    string `toml:"name" json:"name"` // dashboard | weather | calendar | news
	Seconds int    `toml:"seconds" json:"seconds"`
}

// Secrets holds private values: kept in secrets.toml (mode 0600) on the Pi.
type Secrets struct {
	Calendars []CalendarSource `toml:"calendars"`
	Photos    PhotoSecrets     `toml:"photos"`
	Gemini    GeminiSecrets    `toml:"gemini"`
	Sheet     SheetSecrets     `toml:"sheet"`
}

// SheetSecrets: one Google Sheet for settings, with tabs "Albums" and "News",
// and a "Logs" tab PiDesk writes to through a small Apps Script (log_url).
type SheetSecrets struct {
	URL    string `toml:"url"`
	LogURL string `toml:"log_url"`
}

// SheetLink is the settings sheet: [sheet] url, or the older [photos] sheet.
func (c Config) SheetLink() string {
	if c.Secrets.Sheet.URL != "" {
		return c.Secrets.Sheet.URL
	}
	return c.Secrets.Photos.Sheet
}

// GeminiSecrets: key from aistudio.google.com/apikey.
type GeminiSecrets struct {
	APIKey string `toml:"api_key"`
}

type Briefing struct {
	Times   []string `toml:"times"`   // local times a fresh briefing is written, e.g. ["07:00", "18:00"]
	Refresh Duration `toml:"refresh"` // old setting, no longer used
}

type Facts struct {
	Refresh     Duration `toml:"refresh"`      // a new set of facts this often
	GeminiModel string   `toml:"gemini_model"` // "auto" = newest Flash model
	Topics      []string `toml:"topics"`       // for the Gemini fact; empty = built-in list
}

// PhotoSecrets: Google Photos shared-album links ("Share → Create link").
type PhotoSecrets struct {
	Albums []string `toml:"albums"`
	// A Google Sheet with album links in any cell ("Publish to web", or shared
	// as "anyone with the link"). Edit the sheet to add albums.
	Sheet string `toml:"sheet"`
}

type Photos struct {
	Refresh Duration `toml:"refresh"` // re-read the album(s)
	Seconds int      `toml:"seconds"` // per photo
}

// CalendarSource is one Google Calendar "secret address in iCal format".
type CalendarSource struct {
	Name  string `toml:"name"`
	URL   string `toml:"url"`
	Color string `toml:"color"` // optional CSS colour for this calendar's events
}

type Location struct {
	Name      string  `toml:"name"`
	Latitude  float64 `toml:"latitude"`
	Longitude float64 `toml:"longitude"`
	Timezone  string  `toml:"timezone"`
}

// Clock is an extra time zone shown under the main clock.
type Clock struct {
	Label    string `toml:"label" json:"label"`
	Timezone string `toml:"timezone" json:"timezone"`
}

// Presence turns the screen off while your phone is away from the home Wi-Fi.
type Presence struct {
	PhoneMAC  string   `toml:"phone_mac"`  // iPhone: Settings → Wi-Fi → (i) → Wi-Fi Address
	AwayAfter Duration `toml:"away_after"` // not seen this long = away
}

// PC is a computer the ⋯ menu can wake with Wake-on-LAN.
type PC struct {
	Name      string `toml:"name"`
	MAC       string `toml:"mac"`       // e.g. "04-7C-16-E6-76-08"
	IP        string `toml:"ip"`        // to show whether it is on (optional)
	Broadcast string `toml:"broadcast"` // e.g. "192.168.0.255"; default 255.255.255.255
}

type Display struct {
	Theme       string `toml:"theme"` // auto | light | dark | demo
	ShowSeconds bool   `toml:"show_seconds"`
	ShowStats   bool   `toml:"show_stats"` // test overlay: power, temp, CPU, memory

	Backlight         string   `toml:"backlight"`          // sysfs dir; "" = auto-detect
	BrightnessDay     int      `toml:"brightness_day"`     // percent, sunrise → sunset
	BrightnessNight   int      `toml:"brightness_night"`   // percent, evening / when woken
	OffFrom           string   `toml:"off_from"`           // "23:30"; same as off_until = never off
	OffUntil          string   `toml:"off_until"`          // "06:30"
	MorningUntil      string   `toml:"morning_until"`      // "10:00": dimmer from the end of the night until then ("00:00" = never)
	BrightnessMorning int      `toml:"brightness_morning"` // percent in the morning (also ⋯ → Display → Morning)
	WakeFor           Duration `toml:"wake_for"`           // touch at night keeps it on this long
	NightClock        int      `toml:"night_clock"`        // % backlight for the dim night clock (0 = off at night)
}

type Weather struct {
	Refresh Duration `toml:"refresh"`
}

// Duration lets TOML hold values like "30m".
type Duration struct{ time.Duration }

func (d *Duration) UnmarshalText(b []byte) error {
	v, err := time.ParseDuration(string(b))
	if err != nil {
		return err
	}
	d.Duration = v
	return nil
}

func (d Duration) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

// Default is used for any value the file leaves out.
func Default() Config {
	return Config{
		Listen: "127.0.0.1:8080",
		Location: Location{
			Name: "Tucson", Latitude: 32.2226, Longitude: -110.9747, Timezone: "America/Phoenix",
		},
		Units:  "imperial",
		Clocks: []Clock{{Label: "Istanbul", Timezone: "Europe/Istanbul"}},
		Display: Display{
			Theme: "auto", ShowSeconds: true,
			BrightnessDay: 100, BrightnessNight: 50,
			OffFrom: "23:30", OffUntil: "07:00", MorningUntil: "10:00", BrightnessMorning: 8, WakeFor: Duration{10 * time.Second}, NightClock: 12,
		},
		PiScreens: []string{"dashboard", "briefing", "photos"},
		Weather:   Weather{Refresh: Duration{30 * time.Minute}},
		Calendar:  Calendar{Refresh: Duration{10 * time.Minute}, DaysAhead: 14},
		News: News{
			Refresh: Duration{30 * time.Minute}, PerTopic: 10, MaxAge: Duration{72 * time.Hour},
			Topics: DefaultNewsTopics(),
		},
		Photos:   Photos{Refresh: Duration{24 * time.Hour}, Seconds: 10},
		Facts:    Facts{Refresh: Duration{12 * time.Hour}, GeminiModel: "auto"},
		Briefing: Briefing{Times: []string{"07:00", "18:00"}, Refresh: Duration{2 * time.Hour}},
		Presence: Presence{AwayAfter: Duration{20 * time.Minute}},
		Screens: []Screen{
			// Rotating: dashboard ↔ photos. seconds = 0: only via the ‹ › buttons.
			{Name: "dashboard", Seconds: 60},
			{Name: "briefing", Seconds: 60}, // only with a Gemini key
			{Name: "photos", Seconds: 90},   // only when an album link is set
			{Name: "facts", Seconds: 30},
			{Name: "weather", Seconds: 0},
			{Name: "calendar", Seconds: 0},
			{Name: "turkey", Seconds: 30}, // lira, Istanbul, holidays, Turkish news, a photo
			{Name: "stocks", Seconds: 30}, // your holdings (sheet's Stocks tab) and markets
			{Name: "news", Seconds: 0},
		},
	}
}

// DefaultNewsTopics: feeds tested 2026-12-09.
func DefaultNewsTopics() []NewsTopic {
	return []NewsTopic{
		{Name: "Türkiye", Lang: "tr", Feeds: []string{
			"https://feeds.bbci.co.uk/turkce/rss.xml",
			"https://www.ntv.com.tr/gundem.rss",
		}},
		{Name: "Tucson", Feeds: []string{
			"https://tucson.com/search/?f=rss&t=article&c=news/local&l=25&s=start_time&sd=desc",
		}, Search: []string{"Tucson"}},
		{Name: "UArizona", Feeds: []string{
			"https://news.arizona.edu/rss.xml",      // official university news
			"https://www.wildcat.arizona.edu/feed/", // Daily Wildcat (student paper)
		}, Search: []string{"University of Arizona"}},
		{Name: "World", Feeds: []string{
			"https://feeds.bbci.co.uk/news/world/rss.xml",
			"https://feeds.npr.org/1001/rss.xml",
		}},
		{Name: "Tech", Feeds: []string{
			"https://hnrss.org/frontpage",
			"https://feeds.arstechnica.com/arstechnica/index",
			"https://www.theverge.com/rss/index.xml",
		}},
		{Name: "Sports", Feeds: []string{
			"https://www.espn.com/espn/rss/nba/news",
			"https://www.espn.com/espn/rss/soccer/news",
		}, Search: []string{"Champions League"}},
		{Name: "Fenerbahçe", Lang: "tr", Search: []string{"Fenerbahçe"}},
		{Name: "Film & TV", Feeds: []string{ // cinema, series, streaming, the industry
			"https://variety.com/feed/",
			"https://deadline.com/feed/",
			"https://www.hollywoodreporter.com/feed/",
			"https://www.slashfilm.com/feed/",
		}},
	}
}

// LoadSecrets reads secrets.toml into c.Secrets. A missing file is fine
// (features that need a secret just stay off).
func (c *Config) LoadSecrets(path string) error {
	if path == "" {
		return nil
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil
	}
	if _, err := toml.DecodeFile(path, &c.Secrets); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	for i, s := range c.Secrets.Calendars {
		if s.URL == "" {
			return fmt.Errorf("%s: calendars[%d] has no url", path, i)
		}
		if s.Name == "" {
			c.Secrets.Calendars[i].Name = fmt.Sprintf("Calendar %d", i+1)
		}
	}
	if c.Presence.PhoneMAC != "" {
		if _, err := wol.ParseMAC(c.Presence.PhoneMAC); err != nil {
			return fmt.Errorf("%s: presence.phone_mac: %v", path, err)
		}
		if c.Presence.AwayAfter.Duration < 5*time.Minute {
			return fmt.Errorf("%s: presence.away_after must be at least 5m", path)
		}
	}
	if c.PC.MAC != "" {
		if _, err := wol.ParseMAC(c.PC.MAC); err != nil {
			return fmt.Errorf("%s: pc.mac: %v", path, err)
		}
	}
	if lu := c.Secrets.Sheet.LogURL; lu != "" && !strings.HasPrefix(lu, "https://script.google.com/macros/s/") {
		return fmt.Errorf("%s: sheet.log_url must be a https://script.google.com/macros/s/... link", path)
	}
	if sh := c.SheetLink(); sh != "" && !strings.HasPrefix(sh, "https://docs.google.com/spreadsheets/") {
		return fmt.Errorf("%s: photos.sheet must be a https://docs.google.com/spreadsheets/... link", path)
	}
	for i, a := range c.Secrets.Photos.Albums {
		if !strings.HasPrefix(a, "https://") {
			return fmt.Errorf("%s: photos.albums[%d] must be an https:// link", path, i+1)
		}
	}
	return nil
}

// Load reads path over the defaults. A missing file is not an error.
func Load(path string) (Config, error) {
	c := Default()
	if path != "" {
		if _, err := os.Stat(path); err == nil {
			if _, err := toml.DecodeFile(path, &c); err != nil {
				return c, fmt.Errorf("%s: %w", path, err)
			}
		} else if !os.IsNotExist(err) {
			return c, err
		}
	}
	return c, c.validate()
}

func (c Config) validate() error {
	if c.Units != "imperial" && c.Units != "metric" {
		return fmt.Errorf("units must be \"imperial\" or \"metric\", got %q", c.Units)
	}
	if _, err := time.LoadLocation(c.Location.Timezone); err != nil {
		return fmt.Errorf("location.timezone: %w", err)
	}
	for _, k := range c.Clocks {
		if _, err := time.LoadLocation(k.Timezone); err != nil {
			return fmt.Errorf("clocks %q: %w", k.Label, err)
		}
	}
	switch c.Display.Theme {
	case "auto", "light", "dark", "demo":
	default:
		return fmt.Errorf("display.theme must be auto, light, dark or demo, got %q", c.Display.Theme)
	}
	if c.Display.NightClock < 0 || c.Display.NightClock > 100 {
		return fmt.Errorf("display.night_clock must be 0–100 (percent; 0 = screen off at night)")
	}
	for _, v := range []int{c.Display.BrightnessDay, c.Display.BrightnessNight} {
		if v < 1 || v > 100 {
			return fmt.Errorf("display.brightness_day/night must be 1–100 (percent)")
		}
	}
	for _, v := range []string{c.Display.OffFrom, c.Display.OffUntil, c.Display.MorningUntil} {
		var h, m int
		if _, err := fmt.Sscanf(v, "%d:%d", &h, &m); err != nil || h > 23 || m > 59 {
			return fmt.Errorf("display.off_from/off_until/morning_until must look like \"23:30\", got %q", v)
		}
	}
	if c.Display.WakeFor.Duration < 10*time.Second {
		return fmt.Errorf("display.wake_for must be at least 10s")
	}
	if c.Calendar.Refresh.Duration < 2*time.Minute {
		return fmt.Errorf("calendar.refresh must be at least 2m")
	}
	if c.Calendar.DaysAhead < 1 || c.Calendar.DaysAhead > 60 {
		return fmt.Errorf("calendar.days_ahead must be between 1 and 60")
	}
	if c.News.Refresh.Duration < 10*time.Minute {
		return fmt.Errorf("news.refresh must be at least 10m (be polite to news sites)")
	}
	if c.News.PerTopic < 1 || c.News.PerTopic > 20 {
		return fmt.Errorf("news.per_topic must be between 1 and 20")
	}
	for _, t := range c.News.Topics {
		if t.Name == "" || len(t.Feeds)+len(t.Search) == 0 {
			return fmt.Errorf("news topic %q needs a name and at least one feed or search", t.Name)
		}
		if t.Lang != "" && t.Lang != "en" && t.Lang != "tr" {
			return fmt.Errorf("news topic %q: lang must be \"en\" or \"tr\"", t.Name)
		}
	}
	if len(c.Screens) == 0 {
		return fmt.Errorf("at least one [[screens]] entry is needed")
	}
	for _, s := range c.Screens {
		switch s.Name {
		case "dashboard", "briefing", "weather", "calendar", "news", "photos", "facts", "turkey", "stocks":
		default:
			return fmt.Errorf("unknown screen %q (known: dashboard, briefing, weather, calendar, news, photos, facts, turkey, stocks)", s.Name)
		}
		if s.Seconds != 0 && s.Seconds < 5 {
			return fmt.Errorf("screen %q: seconds must be 0 (on demand) or at least 5", s.Name)
		}
	}
	if c.Photos.Refresh.Duration < 30*time.Minute {
		return fmt.Errorf("photos.refresh must be at least 30m")
	}
	if len(c.Briefing.Times) == 0 || len(c.Briefing.Times) > 6 {
		return fmt.Errorf("briefing.times: give 1 to 6 times, e.g. [\"07:00\", \"18:00\"]")
	}
	for _, t := range c.Briefing.Times {
		if _, err := time.Parse("15:04", t); err != nil {
			return fmt.Errorf("briefing.times: %q is not HH:MM", t)
		}
	}
	if c.Facts.Refresh.Duration < 30*time.Minute {
		return fmt.Errorf("facts.refresh must be at least 30m")
	}
	if c.Photos.Seconds < 3 {
		return fmt.Errorf("photos.seconds must be at least 3")
	}
	if c.Weather.Refresh.Duration < 5*time.Minute {
		return fmt.Errorf("weather.refresh must be at least 5m (Open-Meteo updates hourly)")
	}
	return nil
}
