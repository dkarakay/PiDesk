#!/usr/bin/env bash
# PiDesk LLM helper — runs on the PC (WSL). Every few seconds it tells the
# Pi whether the LLM is running and asks whether to start or stop it
# (⋯ → Start LLM on PiDesk). The Pi never connects to the PC; this script
# only makes outgoing requests to the Pi.
#
# Setup (once):
#   mkdir -p ~/.config/pidesk && scp pi:.local/state/pidesk/llm.token ~/.config/pidesk/llm.token
#   chmod 600 ~/.config/pidesk/llm.token
# Run:   bash deploy/pc/pidesk-llm-helper.sh        (keep it running; see the README)
#
# Settings (environment):
#   PIDESK_URL   the Pi                       (default http://192.168.0.5:8080)
#   LLM_DIR      the localLLM scripts folder  (default ~/dev/localLLM/Linux)
#   LLM_START    command that starts the LLM  (default: $LLM_DIR/start-llm.sh, no browser)
#   LLM_STOP     command that stops it        (default: $LLM_DIR/stop-llm.sh all)
#   LLM_HEALTH   URL that answers when ready  (default http://127.0.0.1:3000/health)
set -u

PIDESK_URL="${PIDESK_URL:-http://192.168.0.5:8080}"
LLM_DIR="${LLM_DIR:-$HOME/dev/localLLM/Linux}"
LLM_START="${LLM_START:-bash $LLM_DIR/start-llm.sh}"
LLM_STOP="${LLM_STOP:-bash $LLM_DIR/stop-llm.sh all}"
LLM_HEALTH="${LLM_HEALTH:-http://127.0.0.1:3000/health}"
TOKEN_FILE="$HOME/.config/pidesk/llm.token"
LOG="$HOME/.config/pidesk/llm-helper.log"
EVERY=5

[ -r "$TOKEN_FILE" ] || { echo "No token: copy it from the Pi first (see the top of this file)." >&2; exit 1; }
TOKEN="$(tr -d '[:space:]' < "$TOKEN_FILE")"
mkdir -p "$(dirname "$LOG")"

# Only one helper at a time (by process, not a lock file: the LLM it starts
# would inherit the lock and keep it after the helper stops).
for pid in $(pgrep -f "[p]idesk-llm-helper.sh"); do
    if [ "$pid" != "$$" ] && [ "$pid" != "$PPID" ]; then echo "The helper is already running." >&2; exit 0; fi
done

log() { printf '%s %s\n' "$(date '+%F %T')" "$*" >> "$LOG"; }

start_pid=""
stopping_until=0

state() {
    if curl -sf -m 2 "$LLM_HEALTH" >/dev/null 2>&1; then echo ready; return; fi
    if [ "$(date +%s)" -lt "$stopping_until" ]; then echo stopping; return; fi
    if [ -n "$start_pid" ] && kill -0 "$start_pid" 2>/dev/null; then echo starting; return; fi
    if pgrep -f "[o]pen-webui serve" >/dev/null; then echo starting; return; fi
    echo off
}

log "helper started (Pi: $PIDESK_URL)"
while true; do
    s="$(state)"
    reply="$(curl -s -m 10 -H "X-PiDesk-Token: $TOKEN" "$PIDESK_URL/api/llm/next?state=$s" 2>/dev/null)"
    cmd="$(printf '%s' "$reply" | sed -n 's/.*"cmd":"\([a-z]*\)".*/\1/p')"
    case "$cmd" in
        start)
            if [ "$s" = off ]; then
                log "start requested"
                # LLM_NO_BROWSER: start-llm.sh may skip opening a browser on the PC.
                LLM_NO_BROWSER=1 setsid nohup $LLM_START >> "$LOG" 2>&1 < /dev/null &
                start_pid=$!
            fi
            ;;
        stop)
            log "stop requested"
            stopping_until=$(( $(date +%s) + 30 ))
            $LLM_STOP >> "$LOG" 2>&1 < /dev/null
            start_pid=""
            ;;
    esac
    sleep "$EVERY"
done
