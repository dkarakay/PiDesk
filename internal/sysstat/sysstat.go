// Package sysstat samples Pi health (power, temperature, CPU, memory) for an
// on-screen test overlay. All sources are plain file reads except vcgencmd,
// which runs every 10 s for the sticky throttling flags.
package sysstat

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Stats struct {
	UnderVoltNow  bool    `json:"underVoltNow"`  // live hwmon alarm
	UnderVoltHits int     `json:"underVoltHits"` // 1 s samples with the alarm set, since start
	Throttled     string  `json:"throttled"`     // vcgencmd get_throttled, e.g. "0x50005"
	TempC         float64 `json:"tempC"`
	CPUPercent    float64 `json:"cpuPercent"` // all cores, last 2 s
	FreqMHz       int     `json:"freqMHz"`
	MemUsedMB     int     `json:"memUsedMB"`
	MemTotalMB    int     `json:"memTotalMB"`
	Load1         string  `json:"load1"`
	UptimeSec     int64   `json:"uptimeSec"`
}

type Sampler struct {
	mu    sync.Mutex
	st    Stats
	alarm string // hwmon file, "" if missing

	prevIdle, prevTotal uint64
}

func New() *Sampler {
	s := &Sampler{}
	if m, _ := filepath.Glob("/sys/devices/platform/soc/soc:firmware/raspberrypi-hwmon/hwmon/*/in0_lcrit_alarm"); len(m) > 0 {
		s.alarm = m[0]
	}
	return s
}

func (s *Sampler) Get() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st
}

func (s *Sampler) Run(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for i := 0; ; i++ {
		s.fast()
		if i%2 == 0 {
			s.medium()
		}
		if i%10 == 0 {
			s.vcgencmd(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func readStr(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func readInt(p string) int {
	n, _ := strconv.Atoi(readStr(p))
	return n
}

// fast: the under-voltage alarm, every second so short dips are caught.
func (s *Sampler) fast() {
	if s.alarm == "" {
		return
	}
	on := readStr(s.alarm) == "1"
	s.mu.Lock()
	s.st.UnderVoltNow = on
	if on {
		s.st.UnderVoltHits++
	}
	s.mu.Unlock()
}

func (s *Sampler) medium() {
	var st Stats
	st.TempC = float64(readInt("/sys/class/thermal/thermal_zone0/temp")) / 1000
	st.FreqMHz = readInt("/sys/devices/system/cpu/cpu0/cpufreq/scaling_cur_freq") / 1000
	if f := strings.Fields(readStr("/proc/loadavg")); len(f) > 0 {
		st.Load1 = f[0]
	}
	if f := strings.Fields(readStr("/proc/uptime")); len(f) > 0 {
		u, _ := strconv.ParseFloat(f[0], 64)
		st.UptimeSec = int64(u)
	}
	total, avail := meminfo()
	st.MemTotalMB, st.MemUsedMB = total/1024, (total-avail)/1024

	idle, all := cpuTimes()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.prevTotal > 0 && all > s.prevTotal {
		st.CPUPercent = 100 * (1 - float64(idle-s.prevIdle)/float64(all-s.prevTotal))
	}
	s.prevIdle, s.prevTotal = idle, all
	st.UnderVoltNow, st.UnderVoltHits, st.Throttled = s.st.UnderVoltNow, s.st.UnderVoltHits, s.st.Throttled
	s.st = st
}

func (s *Sampler) vcgencmd(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "vcgencmd", "get_throttled").Output()
	if err != nil {
		return
	}
	v := strings.TrimPrefix(strings.TrimSpace(string(out)), "throttled=")
	s.mu.Lock()
	s.st.Throttled = v
	s.mu.Unlock()
}

func meminfo() (totalKB, availKB int) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		k, v, _ := strings.Cut(sc.Text(), ":")
		n, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(v), " kB"))
		switch k {
		case "MemTotal":
			totalKB = n
		case "MemAvailable":
			availKB = n
		}
	}
	return
}

func cpuTimes() (idle, total uint64) {
	line, _, _ := strings.Cut(readStr("/proc/stat"), "\n")
	f := strings.Fields(line)
	if len(f) < 6 {
		return 0, 0
	}
	for i, v := range f[1:] {
		n, _ := strconv.ParseUint(v, 10, 64)
		total += n
		if i == 3 || i == 4 { // idle, iowait
			idle += n
		}
	}
	return
}
