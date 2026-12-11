# PiDesk — build on WSL, deploy to the Pi over ssh.
#   make run       run locally on http://127.0.0.1:8090 (web/ served from disk: edit and refresh)
#   make test      vet + tests
#   make deploy    cross-compile for the Pi, install and restart it there
#   make shot      screenshot of the real Pi screen -> .cache/pi-screen.png
#   make logs      follow the server log on the Pi
#   make status    service, kiosk and memory status on the Pi
#   make news-now  write a whole new Gemini news briefing now (normally 07:00 and 18:00)

PI      ?= pi
GO      ?= $(shell command -v go 2>/dev/null || echo $(HOME)/.local/go/bin/go)
VERSION := $(shell date +%Y%m%d-%H%M%S)
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: run test build build-pi deploy shot logs status history news-now

run:
	$(GO) run ./cmd/pidesk -dev -config deploy/config.example.toml -secrets .cache/secrets.toml -listen 127.0.0.1:8090 -state .cache/state

test:
	$(GO) vet ./...
	$(GO) test ./...

build:
	$(GO) build -ldflags "$(LDFLAGS)" -o bin/pidesk ./cmd/pidesk

build-pi:
	GOOS=linux GOARCH=arm GOARM=7 CGO_ENABLED=0 $(GO) build -trimpath -ldflags "$(LDFLAGS)" -o bin/pidesk-armv7 ./cmd/pidesk

deploy: test build-pi
	scp -q deploy/install-remote.sh $(PI):/tmp/pidesk-install.sh
	ssh $(PI) 'mkdir -p ~/.local/bin ~/.config/pidesk ~/.config/systemd/user ~/.config/autostart ~/.local/state/pidesk ~/Desktop'
	scp -q bin/pidesk-armv7 $(PI):.local/bin/pidesk.new
	scp -q deploy/pidesk-kiosk.sh $(PI):.local/bin/pidesk-kiosk
	scp -q deploy/pidesk-add-album $(PI):.local/bin/pidesk-add-album
	scp -q deploy/pidesk-set-gemini-key $(PI):.local/bin/pidesk-set-gemini-key
	scp -q deploy/pidesk.service $(PI):.config/systemd/user/pidesk.service
	scp -q deploy/pidesk-kiosk.desktop $(PI):.config/autostart/pidesk-kiosk.desktop
	scp -q deploy/PiDesk.desktop $(PI):Desktop/PiDesk.desktop
	scp -q deploy/config.example.toml $(PI):.config/pidesk/config.example.toml
	scp -q deploy/secrets.example.toml $(PI):.config/pidesk/secrets.example.toml
	ssh $(PI) 'sh /tmp/pidesk-install.sh'
	@echo "Deployed $(VERSION). An open kiosk reloads itself when it sees the new version."

shot:
	ssh $(PI) 'XDG_RUNTIME_DIR=/run/user/$$(id -u) WAYLAND_DISPLAY=wayland-0 grim /tmp/pidesk-shot.png'
	mkdir -p .cache && scp -q $(PI):/tmp/pidesk-shot.png .cache/pi-screen.png
	@echo "saved .cache/pi-screen.png"

logs:
	ssh $(PI) 'tail -n 50 -f ~/.local/state/pidesk/pidesk.log'

status:
	ssh $(PI) 'sh -c "systemctl --user --no-pager status pidesk | head -5; free -m | sed -n 2p"'

# Copy the log of everything PiDesk generated (facts, briefings…) to .cache/pidesk-history.csv
history:
	mkdir -p .cache && scp -q $(PI):.local/state/pidesk/history.csv .cache/pidesk-history.csv && echo "Saved .cache/pidesk-history.csv ($$(wc -l < .cache/pidesk-history.csv) lines)"

# A whole new news briefing now, instead of waiting for 07:00 / 18:00 (uses ~3 Gemini requests).
news-now:
	ssh $(PI) 'curl -s -X POST localhost:8080/api/briefing/rewrite' && echo " — writing; the screens update in a minute or two"
