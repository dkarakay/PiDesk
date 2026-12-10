// Package presence notices when a phone leaves or rejoins the home Wi-Fi:
// every minute it makes the phone answer ARP (iPhones answer even asleep,
// in a pocket) and reads the Pi kernel's neighbour table. Not seen for
// AwayAfter → Away(); seen again → Home().
package presence

import (
	"context"
	"log/slog"
	"net"
	"os/exec"
	"strings"
	"sync"
	"time"
)

type Watcher struct {
	MAC       net.HardwareAddr
	AwayAfter time.Duration
	Away      func()
	Home      func()
	Log       *slog.Logger

	mu       sync.Mutex
	lastSeen time.Time
	away     bool
	ip       string
}

type Status struct {
	Home     bool   `json:"home"`
	LastSeen int64  `json:"lastSeen"` // unix seconds
	IP       string `json:"ip,omitempty"`
}

func (w *Watcher) Status() Status {
	w.mu.Lock()
	defer w.mu.Unlock()
	return Status{Home: !w.away, LastSeen: w.lastSeen.Unix(), IP: w.ip}
}

func (w *Watcher) Run(ctx context.Context) {
	w.mu.Lock()
	w.lastSeen = time.Now() // assume home at start
	w.mu.Unlock()
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		w.check(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (w *Watcher) check(ctx context.Context) {
	ip := w.findIP(ctx)
	seen := false
	if ip != "" {
		poke(ip)
		seen = waitReachable(ctx, ip, 4*time.Second)
	}
	if !seen { // not found or changed address: ask the whole home network
		sweep()
		sleep(ctx, 3*time.Second)
		if ip = w.findIP(ctx); ip != "" {
			seen = state(ctx, ip) == "REACHABLE"
		}
	}
	now := time.Now()
	w.mu.Lock()
	if seen {
		w.lastSeen, w.ip = now, ip
	}
	goAway := !w.away && now.Sub(w.lastSeen) >= w.AwayAfter
	comeHome := w.away && seen
	if goAway {
		w.away = true
	}
	if comeHome {
		w.away = false
	}
	w.mu.Unlock()
	if goAway {
		w.Log.Info("presence: phone gone, screen off")
		w.Away()
	}
	if comeHome {
		w.Log.Info("presence: phone back, screen on")
		w.Home()
	}
}

// findIP looks the phone's MAC up in the neighbour table.
func (w *Watcher) findIP(ctx context.Context) string {
	out, err := exec.CommandContext(ctx, "ip", "-4", "neigh", "show").Output()
	if err != nil {
		return ""
	}
	mac := strings.ToLower(w.MAC.String())
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		for i := 0; i+1 < len(f); i++ {
			if f[i] == "lladdr" && strings.ToLower(f[i+1]) == mac {
				return f[0]
			}
		}
	}
	return ""
}

func state(ctx context.Context, ip string) string {
	out, err := exec.CommandContext(ctx, "ip", "neigh", "show", ip).Output()
	if err != nil {
		return ""
	}
	f := strings.Fields(string(out))
	if len(f) == 0 {
		return ""
	}
	return f[len(f)-1]
}

func waitReachable(ctx context.Context, ip string, d time.Duration) bool {
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		switch state(ctx, ip) {
		case "REACHABLE":
			return true
		case "FAILED":
			return false
		}
		sleep(ctx, 400*time.Millisecond)
	}
	return false
}

// poke sends one empty UDP packet: the kernel has to (re)check the address.
func poke(ip string) {
	if c, err := net.Dial("udp4", net.JoinHostPort(ip, "9")); err == nil {
		c.Write(nil)
		c.Close()
	}
}

// sweep pokes every address of the Pi's home network (/24).
func sweep() {
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		n, ok := a.(*net.IPNet)
		if !ok || n.IP.To4() == nil || n.IP.IsLoopback() || !n.IP.IsPrivate() {
			continue
		}
		base := n.IP.To4().Mask(net.CIDRMask(24, 32))
		for i := 1; i < 255; i++ {
			poke(net.IPv4(base[0], base[1], base[2], byte(i)).String())
		}
		return
	}
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}
