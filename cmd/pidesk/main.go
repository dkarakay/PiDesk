// Command pidesk is the PiDesk display server: it fetches data for the
// widgets, caches it, and serves the dashboard page to the kiosk browser.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	_ "time/tzdata" // time zones even on a minimal OS

	"pidesk/internal/article"
	"pidesk/internal/config"
	"pidesk/internal/display"
	"pidesk/internal/history"
	"pidesk/internal/hub"
	"pidesk/internal/llmctl"
	"pidesk/internal/presence"
	"pidesk/internal/providers/alerts"
	"pidesk/internal/providers/briefing"
	"pidesk/internal/providers/calendar"
	"pidesk/internal/providers/countdown"
	"pidesk/internal/providers/facts"
	"pidesk/internal/providers/health"
	"pidesk/internal/providers/news"
	"pidesk/internal/providers/photos"
	"pidesk/internal/providers/quiz"
	"pidesk/internal/providers/scores"
	"pidesk/internal/providers/stocks"
	"pidesk/internal/providers/tasks"
	"pidesk/internal/providers/turkey"
	"pidesk/internal/providers/weather"
	"pidesk/internal/sheet"
	"pidesk/internal/sysstat"
	"pidesk/internal/wol"
	"pidesk/web"
)

var version = "dev"

func main() {
	cfgPath := flag.String("config", "", "path to config.toml (defaults are used if omitted)")
	secretsPath := flag.String("secrets", "", "path to secrets.toml (private calendar links etc.)")
	stateDir := flag.String("state", "", "directory for the offline cache (empty = no disk cache)")
	listen := flag.String("listen", "", "override config's listen address, e.g. 127.0.0.1:8080")
	dev := flag.Bool("dev", false, "serve web/ from disk instead of the embedded copy (edit and refresh)")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Parse()

	if *showVersion {
		fmt.Println(version)
		return
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		log.Error("config", "err", err)
		os.Exit(1)
	}
	if err := cfg.LoadSecrets(*secretsPath); err != nil {
		log.Error("secrets", "err", err)
		os.Exit(1)
	}
	if *listen != "" {
		cfg.Listen = *listen
	}
	loc, _ := time.LoadLocation(cfg.Location.Timezone) // validated by config.Load
	// Calendar times without a zone ("floating") mean local time at the display.
	time.Local = loc
	client := &http.Client{Timeout: 20 * time.Second}

	providers := []hub.Provider{
		&weather.Provider{
			Lat: cfg.Location.Latitude, Lon: cfg.Location.Longitude, Timezone: cfg.Location.Timezone,
			Imperial: cfg.Units == "imperial", Every: cfg.Weather.Refresh.Duration, Client: client,
		},
	}
	if len(cfg.News.Topics) > 0 {
		var topics []news.Topic
		for _, t := range cfg.News.Topics {
			topics = append(topics, news.Topic{Name: t.Name, Feeds: t.Feeds, Search: t.Search, Lang: t.Lang})
		}
		providers = append(providers, &news.Provider{
			Topics: topics, PerTopic: cfg.News.PerTopic, MaxAge: cfg.News.MaxAge.Duration,
			Every: cfg.News.Refresh.Duration, Client: client, FromSheet: newsFromSheet(cfg.SheetLink(), client),
		})
	}
	if len(cfg.Secrets.Calendars) > 0 {
		var srcs []calendar.Source
		for _, c := range cfg.Secrets.Calendars {
			srcs = append(srcs, calendar.Source{Name: c.Name, URL: c.URL, Color: c.Color})
		}
		providers = append(providers, &calendar.Provider{
			Sources: srcs, Location: loc, DaysAhead: cfg.Calendar.DaysAhead,
			Every: cfg.Calendar.Refresh.Duration, Client: client,
		})
		log.Info("calendar enabled", "calendars", len(srcs))
	} else {
		log.Info("calendar disabled: no [[calendars]] in secrets file")
	}
	providers = append(providers, &alerts.Provider{Lat: cfg.Location.Latitude, Lon: cfg.Location.Longitude, Every: 5 * time.Minute, Client: client})
	providers = append(providers, &scores.Provider{Every: 10 * time.Minute, Client: client, Favorites: []string{"Fenerbahce", "Fenerbahçe", "Arizona Wildcats", "Houston Rockets"}})
	var taskSrc *tasks.Provider
	if u := cfg.Secrets.Sheet.LogURL; u != "" { // the same Apps Script serves the Logs tab and Google Tasks
		taskSrc = &tasks.Provider{URL: u, Every: 5 * time.Minute, Client: client}
		providers = append(providers, taskSrc)
	}
	providers = append(providers, &turkey.Provider{Every: time.Hour, Client: client, Dir: *stateDir})
	providers = append(providers, &stocks.Provider{Sheet: cfg.Secrets.Sheet.LogURL, Client: client}) // holdings from the sheet's Stocks tab

	var hist *history.Log
	if *stateDir != "" {
		hist = &history.Log{Path: filepath.Join(*stateDir, "history.csv"), Remote: cfg.Secrets.Sheet.LogURL, Client: client}
	}
	var gem *facts.Gemini
	if cfg.Secrets.Gemini.APIKey != "" {
		gem = &facts.Gemini{Key: cfg.Secrets.Gemini.APIKey, Model: cfg.Facts.GeminiModel,
			Client: &http.Client{Timeout: 150 * time.Second}, Topics: cfg.Facts.Topics}
	}
	var h *hub.Hub // set below; providers read each other's data (and their own cache) from it
	factsProvider := &facts.Provider{Every: cfg.Facts.Refresh.Duration, Client: client, Location: loc, Gemini: gem, History: hist,
		Prev: func() (json.RawMessage, bool) {
			env, ok := h.Snapshot()["facts"]
			if !ok || env.Data == nil {
				return nil, false
			}
			b, err := json.Marshal(env.Data)
			return b, err == nil
		}}
	providers = append(providers, factsProvider)
	log.Info("facts enabled", "gemini", gem != nil)

	var briefer *briefing.Provider
	if gem != nil && len(cfg.News.Topics) > 0 {
		briefer = &briefing.Provider{
			Gemini: gem, Every: cfg.Briefing.Refresh.Duration, History: hist,
			News: func() (news.News, time.Time, bool) {
				env, ok := h.Snapshot()["news"]
				if !ok {
					return news.News{}, time.Time{}, false
				}
				n, ok := briefing.FromRaw(env.Data)
				return n, env.FetchedAt, ok
			},
			Log: log, Times: cfg.Briefing.Times, Loc: loc,
			Read: (&article.Reader{Client: &http.Client{}}).Text,
			Prev: func() (json.RawMessage, bool) {
				env, ok := h.Snapshot()["briefing"]
				if !ok || env.Data == nil {
					return nil, false
				}
				b, err := json.Marshal(env.Data)
				return b, err == nil
			},
		}
		providers = append(providers, briefer)
		log.Info("briefing enabled")
	}
	if gem != nil {
		providers = append(providers, &quiz.Provider{Gemini: gem, Location: loc, History: hist,
			Prev: func() (json.RawMessage, bool) {
				env, ok := h.Snapshot()["quiz"]
				if !ok {
					return nil, false
				}
				b, err := json.Marshal(env.Data)
				return b, err == nil
			}})
	}

	if link := cfg.SheetLink(); link != "" {
		providers = append(providers, &countdown.Provider{Sheet: link, Client: client, Every: 30 * time.Minute, Location: loc})
	}
	providers = append(providers, &health.Provider{Every: time.Minute, Disk: "/", Location: loc,
		Sources: func() map[string]hub.Envelope { return h.Snapshot() },
		Names: map[string]string{"weather": "Weather", "calendar": "Calendar", "news": "News", "photos": "Photos",
			"facts": "Facts", "briefing": "News summary", "turkey": "Türkiye page", "quiz": "Quiz", "countdown": "Countdowns"}})

	var photoStore *photos.Store
	if len(cfg.Secrets.Photos.Albums) > 0 || cfg.SheetLink() != "" {
		if *stateDir != "" {
			photoStore = &photos.Store{Dir: filepath.Join(*stateDir, "photos"), Client: client, Log: log, Gap: 2 * time.Second}
		}
		providers = append(providers, &photos.Provider{
			Albums: cfg.Secrets.Photos.Albums, Sheet: cfg.SheetLink(), Every: cfg.Photos.Refresh.Duration, Client: client, Store: photoStore, Log: log,
		})
		log.Info("photos enabled", "albums", len(cfg.Secrets.Photos.Albums), "sheet", cfg.SheetLink() != "")
	}
	localPhotos = photoStore != nil
	h = hub.New(*stateDir, log, providers...)
	if photoStore != nil {
		// After a restart the hub may reuse its cached list instead of reading
		// the album again; give that list to the store so copies keep filling in.
		if photoStore.Resume() {
			// the whole list, saved by the store itself
		} else if env, ok := h.Snapshot()["photos"]; ok && len(env.Data) > 0 {
			var cached photos.Photos
			if json.Unmarshal(env.Data, &cached) == nil {
				photoStore.Sync(cached.Items)
			}
		}
	}

	offFrom, _ := display.ParseClock(cfg.Display.OffFrom) // validated by config.Load
	offUntil, _ := display.ParseClock(cfg.Display.OffUntil)
	morning, _ := display.ParseClock(cfg.Display.MorningUntil)
	disp := display.New(display.Config{
		Backlight: cfg.Display.Backlight, DayPercent: cfg.Display.BrightnessDay,
		NightPercent: cfg.Display.BrightnessNight, OffFrom: offFrom, OffUntil: offUntil, MorningUntil: morning, MorningPercent: cfg.Display.BrightnessMorning, ClockPercent: cfg.Display.NightClock,
		OffEnabled: cfg.Display.OffFrom != cfg.Display.OffUntil, WakeFor: cfg.Display.WakeFor.Duration,
		Lat: cfg.Location.Latitude, Lon: cfg.Location.Longitude, Location: loc,
		Hold: func() bool { // "Close display": the kiosk launcher waits while this file exists
			if *stateDir == "" {
				return false
			}
			_, err := os.Stat(filepath.Join(*stateDir, "kiosk-closed"))
			return err == nil
		},
	}, log)

	var static fs.FS = web.FS
	if *dev {
		static = os.DirFS("web")
		log.Info("dev mode: serving ./web from disk")
	}

	mux := http.NewServeMux()
	mux.Handle("GET /", noCache(http.FileServerFS(static)))
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]string{"status": "ok", "version": version})
	})
	mux.HandleFunc("GET /api/state", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, stateResponse{Config: publicConfig(cfg), Providers: h.Snapshot(), Display: disp.State(), Version: version})
	})
	// Write a whole new news briefing now (make news-now); normally it is
	// written only at the set times.
	mux.HandleFunc("POST /api/briefing/rewrite", func(w http.ResponseWriter, r *http.Request) {
		if briefer == nil {
			http.Error(w, "no briefing (needs a Gemini key)", http.StatusNotFound)
			return
		}
		briefer.RewriteNow()
		h.RefreshOne("briefing")
		writeJSON(w, map[string]bool{"ok": true})
	})
	// Tick off a Google Task from the screen.
	mux.HandleFunc("POST /api/tasks/done", func(w http.ResponseWriter, r *http.Request) {
		if taskSrc == nil {
			http.Error(w, "no tasks script", http.StatusNotFound)
			return
		}
		var t struct{ List, ID string }
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&t); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
		defer cancel()
		if err := taskSrc.Done(ctx, t.List, t.ID); err != nil {
			log.Warn("task done", "err", err)
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		h.RefreshOne("tasks")
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/refresh", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]bool{"started": h.Refresh(20 * time.Second)})
	})
	stats := sysstat.New() // cheap: a few file reads a second
	mux.HandleFunc("GET /api/sys", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, stats.Get()) })
	mux.HandleFunc("POST /api/display/sleep", func(w http.ResponseWriter, r *http.Request) {
		disp.Sleep()
		writeJSON(w, map[string]bool{"ok": true})
	})
	// Night hours and style, changed from the ⋯ menu (kept across restarts).
	nightFile := ""
	if *stateDir != "" {
		nightFile = filepath.Join(*stateDir, "night.json")
		if b, err := os.ReadFile(nightFile); err == nil {
			var n display.NightSetting
			if json.Unmarshal(b, &n) == nil {
				if err := disp.SetNight(n); err != nil {
					log.Warn("night setting ignored", "err", err)
				}
			}
		}
	}
	// "Close display" (⋯ menu, Pi only): the kiosk launcher keeps Chromium
	// closed while this file exists, so the normal desktop shows.
	// Watchdog: the Pi's own page checks in every minute. Silent for 5
	// minutes (Chromium frozen or crashed, e.g. after a power dip) while the
	// kiosk is meant to be up: close Chromium; the kiosk launcher starts it again.
	var alive atomic.Int64
	alive.Store(time.Now().Unix()) // also catches a Chromium that never loads the page after a boot
	mux.HandleFunc("POST /api/kiosk/alive", func(w http.ResponseWriter, r *http.Request) {
		alive.Store(time.Now().Unix())
		w.WriteHeader(http.StatusNoContent)
	})
	go func() {
		for range time.Tick(time.Minute) {
			last := alive.Load()
			if time.Since(time.Unix(last, 0)) < 5*time.Minute {
				continue
			}
			if *stateDir != "" {
				if _, err := os.Stat(filepath.Join(*stateDir, "kiosk-closed")); err == nil {
					continue // closed on purpose
				}
			}
			log.Warn("kiosk: page silent for 5 minutes, restarting Chromium")
			alive.Store(time.Now().Unix()) // give the new one time to start
			exec.Command("pkill", "-f", "chromium.*pidesk/chromium").Run()
			time.Sleep(15 * time.Second)
			exec.Command("pkill", "-9", "-f", "chromium.*pidesk/chromium").Run() // if it ignored the first
		}
	}()
	// ⋯ → Developer → Restart Pi. Needs the polkit rule from the README
	// (deploy/50-pidesk-reboot.rules); without it the reboot is refused.
	mux.HandleFunc("POST /api/system/reboot", func(w http.ResponseWriter, r *http.Request) {
		out, err := exec.Command("systemctl", "reboot").CombinedOutput()
		if err != nil {
			log.Warn("reboot refused", "err", err, "out", strings.TrimSpace(string(out)))
			http.Error(w, "reboot not allowed (see README: Restart button)", http.StatusForbidden)
			return
		}
		log.Info("rebooting (⋯ → Restart Pi)")
		writeJSON(w, map[string]bool{"ok": true})
	})
	// ⋯ → Developer → Open terminal: exit to the desktop and open a terminal
	// window there (for a keyboard plugged into the Pi).
	mux.HandleFunc("POST /api/kiosk/terminal", func(w http.ResponseWriter, r *http.Request) {
		if *stateDir == "" {
			http.Error(w, "no state dir", http.StatusNotImplemented)
			return
		}
		if err := os.WriteFile(filepath.Join(*stateDir, "kiosk-closed"), nil, 0o644); err != nil {
			http.Error(w, "cannot close", http.StatusInternalServerError)
			return
		}
		disp.Wake()
		writeJSON(w, map[string]bool{"ok": true})
		go func() {
			time.Sleep(500 * time.Millisecond)
			exec.Command("pkill", "-f", "chromium.*pidesk/chromium").Run()
			time.Sleep(1500 * time.Millisecond)
			cmd := exec.Command("x-terminal-emulator")
			cmd.Dir = os.Getenv("HOME")
			if err := cmd.Start(); err != nil {
				log.Warn("terminal", "err", err)
				return
			}
			go cmd.Wait() // no zombie when it is closed
		}()
	})
	mux.HandleFunc("POST /api/kiosk/close", func(w http.ResponseWriter, r *http.Request) {
		if *stateDir == "" {
			http.Error(w, "no state dir", http.StatusNotImplemented)
			return
		}
		if err := os.WriteFile(filepath.Join(*stateDir, "kiosk-closed"), nil, 0o644); err != nil {
			http.Error(w, "cannot close", http.StatusInternalServerError)
			return
		}
		disp.Wake() // normal brightness right away (the hold keeps it so)
		writeJSON(w, map[string]bool{"ok": true})
		go func() {
			time.Sleep(500 * time.Millisecond)
			exec.Command("pkill", "-f", "chromium.*pidesk/chromium").Run()
		}()
	})
	mux.HandleFunc("POST /api/display/preview", func(w http.ResponseWriter, r *http.Request) {
		var p struct {
			Percent int `json:"percent"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&p); err != nil || p.Percent < 1 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		disp.Preview(p.Percent)
		writeJSON(w, map[string]bool{"ok": true})
	})
	// Guest mode (stocks hidden) is the normal state; turning it off shows
	// them for display.PrivateFor, and a restart hides them again.
	mux.HandleFunc("POST /api/display/guest", func(w http.ResponseWriter, r *http.Request) {
		on := !disp.Guest()
		disp.SetGuest(on)
		writeJSON(w, map[string]bool{"guest": on})
	})
	mux.HandleFunc("POST /api/display/nightnow", func(w http.ResponseWriter, r *http.Request) {
		disp.NightNow()
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/display/night", func(w http.ResponseWriter, r *http.Request) {
		var n display.NightSetting
		if err := json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&n); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if err := disp.SetNight(n); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if nightFile != "" {
			b, _ := json.Marshal(disp.Night())
			if err := os.WriteFile(nightFile, b, 0o644); err != nil {
				log.Warn("night setting not saved", "err", err)
			}
		}
		writeJSON(w, disp.Night())
	})
	mux.HandleFunc("POST /api/display/wake", func(w http.ResponseWriter, r *http.Request) {
		disp.Wake()
		writeJSON(w, map[string]bool{"ok": true})
	})
	if pc := cfg.PC; pc.MAC != "" {
		mac, _ := wol.ParseMAC(pc.MAC) // checked when the config was loaded
		mux.HandleFunc("GET /api/pc", func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, map[string]any{"name": pc.Name, "online": wol.Online(r.Context(), pc.IP), "known": pc.IP != ""})
		})
		mux.HandleFunc("POST /api/pc/wake", func(w http.ResponseWriter, r *http.Request) {
			if err := wol.Send(mac, pc.Broadcast); err != nil {
				log.Warn("wake-on-lan", "err", err)
				http.Error(w, "could not send", http.StatusInternalServerError)
				return
			}
			log.Info("wake-on-lan sent", "pc", pc.Name)
			writeJSON(w, map[string]bool{"ok": true})
		})
		// The local LLM on the PC: the ⋯ menu asks, a helper on the PC polls.
		if *stateDir != "" {
			if llm, err := llmctl.New(*stateDir); err != nil {
				log.Warn("llm control off", "err", err)
			} else {
				llmControl = true
				mux.HandleFunc("GET /api/llm", func(w http.ResponseWriter, r *http.Request) {
					writeJSON(w, llm.Status())
				})
				mux.HandleFunc("POST /api/llm/{cmd}", func(w http.ResponseWriter, r *http.Request) {
					cmd := r.PathValue("cmd")
					if cmd != "start" && cmd != "stop" {
						http.NotFound(w, r)
						return
					}
					if cmd == "start" && !llm.Status().Helper { // PC asleep or off: wake it first
						if err := wol.Send(mac, pc.Broadcast); err != nil {
							log.Warn("wake-on-lan", "err", err)
						}
					}
					llm.Request(cmd)
					log.Info("llm requested", "cmd", cmd)
					writeJSON(w, llm.Status())
				})
				// The PC helper: reports the state, gets the next command.
				mux.HandleFunc("GET /api/llm/next", func(w http.ResponseWriter, r *http.Request) {
					if !llm.Authorized(r.Header.Get("X-PiDesk-Token")) {
						http.Error(w, "forbidden", http.StatusForbidden)
						return
					}
					id, cmd := llm.Next(r.URL.Query().Get("state"))
					writeJSON(w, map[string]any{"id": id, "cmd": cmd})
				})
			}
		}
	}
	// Away / home, e.g. from iPhone Shortcuts: screen off until home again.
	mux.HandleFunc("POST /api/display/away", func(w http.ResponseWriter, r *http.Request) {
		disp.Away()
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("POST /api/display/home", func(w http.ResponseWriter, r *http.Request) {
		disp.Home()
		writeJSON(w, map[string]bool{"ok": true})
	})
	var watcher *presence.Watcher
	if cfg.Presence.PhoneMAC != "" {
		mac, _ := wol.ParseMAC(cfg.Presence.PhoneMAC)
		watcher = &presence.Watcher{MAC: mac, AwayAfter: cfg.Presence.AwayAfter.Duration, Away: disp.Away, Home: disp.Home, Log: log}
		mux.HandleFunc("GET /api/presence", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, watcher.Status()) })
		log.Info("presence enabled", "away_after", cfg.Presence.AwayAfter.Duration)
	}
	mux.HandleFunc("GET /events", func(w http.ResponseWriter, r *http.Request) { serveEvents(w, r, h, disp) })

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv := &http.Server{Addr: cfg.Listen, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		srv.Shutdown(shutdown)
	}()
	go h.Run(ctx)
	go disp.Run(ctx)
	go stats.Run(ctx)
	if watcher != nil {
		go watcher.Run(ctx)
	}

	log.Info("PiDesk listening", "addr", "http://"+cfg.Listen, "version", version)
	// IPv4 only: the home network uses private 192.168.x addresses, while the
	// Pi's IPv6 addresses can be public (reachable from the internet if the
	// router lets them through).
	ln, err := net.Listen("tcp4", cfg.Listen)
	if err != nil {
		log.Error("server", "err", err)
		os.Exit(1)
	}
	if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("server", "err", err)
		os.Exit(1)
	}
}

type stateResponse struct {
	Version   string                  `json:"version"`
	Config    clientConfig            `json:"config"`
	Providers map[string]hub.Envelope `json:"providers"`
	Display   display.State           `json:"display"`
}

// clientConfig is the part of the config the page needs (never secrets).
type clientConfig struct {
	Location    string          `json:"location"`
	Timezone    string          `json:"timezone"`
	Clocks      []config.Clock  `json:"clocks"`
	Theme       string          `json:"theme"`
	ShowSeconds bool            `json:"showSeconds"`
	ShowStats   bool            `json:"showStats"`
	Screens     []config.Screen `json:"screens"`
	PiScreens   []string        `json:"piScreens"`
	HasCalendar bool            `json:"hasCalendar"`
	HasPhotos   bool            `json:"hasPhotos"`
	HasBriefing bool            `json:"hasBriefing"`
	LocalPhotos bool            `json:"localPhotos"`
	PhotoSecs   int             `json:"photoSeconds"`
	PC          string          `json:"pc,omitempty"`  // name of the PC the ⋯ menu can wake
	LLM         bool            `json:"llm,omitempty"` // the ⋯ menu can start the PC's LLM
}

var localPhotos bool // set in main when a state dir keeps photo copies
var llmControl bool  // set in main when the LLM start/stop button works

func publicConfig(c config.Config) clientConfig {
	return clientConfig{
		Location: c.Location.Name, Timezone: c.Location.Timezone, Clocks: c.Clocks,
		Theme: c.Display.Theme, ShowSeconds: c.Display.ShowSeconds,
		ShowStats: c.Display.ShowStats,
		Screens:   c.Screens, PiScreens: c.PiScreens, HasCalendar: len(c.Secrets.Calendars) > 0,
		HasPhotos:   len(c.Secrets.Photos.Albums) > 0 || c.SheetLink() != "",
		HasBriefing: c.Secrets.Gemini.APIKey != "" && len(c.News.Topics) > 0,
		PhotoSecs:   c.Photos.Seconds, LocalPhotos: localPhotos,
		PC: pcName(c.PC), LLM: llmControl,
	}
}

// serveEvents streams provider updates as Server-Sent Events.
func serveEvents(w http.ResponseWriter, r *http.Request, h *hub.Hub, disp *display.Controller) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	updates, unsubscribe := h.Subscribe()
	defer unsubscribe()
	dispUpdates, unsubDisp := disp.Subscribe()
	defer unsubDisp()

	fmt.Fprint(w, "retry: 3000\n\n")
	flusher.Flush()
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
		case u := <-updates:
			b, _ := json.Marshal(u)
			fmt.Fprintf(w, "event: update\ndata: %s\n\n", b)
		case st := <-dispUpdates:
			b, _ := json.Marshal(st)
			fmt.Fprintf(w, "event: display\ndata: %s\n\n", b)
		}
		flusher.Flush()
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

// noCache makes the kiosk always pick up a freshly deployed page.
func noCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		next.ServeHTTP(w, r)
	})
}

// newsFromSheet reads the news categories from the sheet's News tab (nil
// when there is no sheet, or it cannot be read tab by tab).
func newsFromSheet(link string, client *http.Client) func(ctx context.Context) ([]news.Topic, error) {
	if !sheet.ByTab(link) {
		return nil
	}
	return func(ctx context.Context) ([]news.Topic, error) {
		rows, err := sheet.Read(ctx, client, link, "News")
		if err != nil {
			return nil, err
		}
		return news.TopicsFromRows(rows), nil
	}
}

func pcName(pc config.PC) string {
	if pc.MAC == "" {
		return ""
	}
	if pc.Name == "" {
		return "PC"
	}
	return pc.Name
}
