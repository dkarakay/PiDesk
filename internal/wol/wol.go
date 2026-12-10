// Package wol wakes a PC with a Wake-on-LAN "magic packet" and checks
// whether it is on.
package wol

import (
	"context"
	"errors"
	"net"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// ParseMAC accepts 04-7C-16-E6-76-08, 04:7c:16:e6:76:08 or 047C16E67608.
func ParseMAC(s string) (net.HardwareAddr, error) {
	s = strings.ReplaceAll(strings.ReplaceAll(strings.TrimSpace(s), "-", ""), ":", "")
	if len(s) != 12 {
		return nil, errors.New("MAC address must have 12 hex digits")
	}
	return net.ParseMAC(s[0:2] + ":" + s[2:4] + ":" + s[4:6] + ":" + s[6:8] + ":" + s[8:10] + ":" + s[10:12])
}

// Packet is 6×0xFF followed by the MAC 16 times.
func Packet(mac net.HardwareAddr) []byte {
	p := make([]byte, 0, 102)
	for i := 0; i < 6; i++ {
		p = append(p, 0xFF)
	}
	for i := 0; i < 16; i++ {
		p = append(p, mac...)
	}
	return p
}

// Send broadcasts the magic packet (ports 9 and 7) a few times.
func Send(mac net.HardwareAddr, broadcast string) error {
	if broadcast == "" {
		broadcast = "255.255.255.255"
	}
	pkt := Packet(mac)
	var last error
	sent := false
	for try := 0; try < 3; try++ {
		for _, port := range []string{"9", "7"} {
			c, err := net.Dial("udp4", net.JoinHostPort(broadcast, port))
			if err != nil {
				last = err
				continue
			}
			if _, err := c.Write(pkt); err != nil {
				last = err
			} else {
				sent = true
			}
			c.Close()
		}
		time.Sleep(100 * time.Millisecond)
	}
	if !sent {
		return last
	}
	return nil
}

// Online reports whether the PC answers on the network. A TCP connection to
// a common Windows port that connects or is refused means it is up; Windows'
// firewall usually ignores those, so it then asks the Pi's kernel whether
// the PC answered ARP (which no firewall blocks) after the attempt.
func Online(ctx context.Context, ip string) bool {
	if ip == "" {
		return false
	}
	ch := make(chan bool, 3)
	for _, port := range []string{"445", "135", "3389"} {
		go func(port string) {
			d := net.Dialer{Timeout: 1500 * time.Millisecond}
			c, err := d.DialContext(ctx, "tcp4", net.JoinHostPort(ip, port))
			if err == nil {
				c.Close()
				ch <- true
				return
			}
			ch <- errors.Is(err, syscall.ECONNREFUSED)
		}(port)
	}
	up := false
	for i := 0; i < 3; i++ {
		if <-ch {
			up = true
		}
	}
	if up {
		return true
	}
	// The attempts above made the kernel (re)check the PC's address.
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		switch neighState(ctx, ip) {
		case "REACHABLE", "PERMANENT":
			return true
		case "FAILED", "INCOMPLETE", "":
			return false
		}
		select { // STALE / DELAY / PROBE: still checking
		case <-ctx.Done():
			return false
		case <-time.After(500 * time.Millisecond):
		}
		net.DialTimeout("tcp4", net.JoinHostPort(ip, "445"), 300*time.Millisecond)
	}
	return false
}

// neighState is the kernel's ARP state for ip ("REACHABLE", "STALE", …).
func neighState(ctx context.Context, ip string) string {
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
