#!/bin/sh
# Usage: measure.sh [seconds]  — Chromium memory (PSS, MB) and average CPU % over the window
DUR=${1:-30}
pids=$(pgrep -f "pidesk-eval/chromium-profile" | tr "\n" " ")
[ -z "$pids" ] && { echo "chromium not running"; exit 1; }
pss=0; rss=0
for p in $pids; do
  v=$(awk "/^Pss:/{print \$2}" /proc/$p/smaps_rollup 2>/dev/null); pss=$((pss + ${v:-0}))
  r=$(awk "/^VmRSS:/{print \$2}" /proc/$p/status 2>/dev/null); rss=$((rss + ${r:-0}))
done
t() { for p in $pids; do awk "{print \$14+\$15}" /proc/$p/stat 2>/dev/null; done | awk "{s+=\$1} END{print s}"; }
a=$(t); sleep $DUR; b=$(t)
hz=$(getconf CLK_TCK)
echo "processes: $(echo $pids | wc -w)"
echo "PSS total: $((pss/1024)) MB   (RSS sum: $((rss/1024)) MB, double-counts shared libs)"
echo "CPU avg over ${DUR}s: $(awk -v a=$a -v b=$b -v hz=$hz -v d=$DUR "BEGIN{printf \"%.1f%% of one core\", (b-a)/hz/d*100}")"
free -m | sed -n 1,2p
echo "SoC temp: $(vcgencmd measure_temp 2>/dev/null)"
