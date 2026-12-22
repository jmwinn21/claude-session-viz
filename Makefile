.PHONY: tui app test mod install windows icons
tui:  ## static binary, any OS, no desktop window
	CGO_ENABLED=0 go build -o bin/csviz ./cmd/csviz
app:  ## desktop build; Linux needs gtk3 + webkit2gtk-4.1 (on macOS/Windows drop webkit2_41)
	go build -tags desktop,production,webkit2_41 -o bin/csviz ./cmd/csviz
# install builds the desktop version when it can (macOS, or Linux with GTK + WebKit), otherwise the
# static one, and copies it to BINDIR.
BINDIR ?= $(HOME)/.local/bin
install:
	@if [ "$$(uname)" = Darwin ]; then CGO_LDFLAGS="-framework UniformTypeIdentifiers" go build -tags desktop,production -o bin/csviz ./cmd/csviz; \
	elif pkg-config --exists gtk+-3.0 webkit2gtk-4.1 2>/dev/null; then $(MAKE) --no-print-directory app; \
	else echo "GTK or WebKit not found: building without the desktop window (csviz app)"; $(MAKE) --no-print-directory tui; fi
	# copy, then rename over: a running csviz (serve, the app) keeps the file busy for cp
	mkdir -p $(BINDIR) && cp bin/csviz $(BINDIR)/csviz.new && mv -f $(BINDIR)/csviz.new $(BINDIR)/csviz
	@echo "installed $(BINDIR)/csviz"
test:
	go test ./...

# App icons for the PWA (internal/web/assets/icon-*.png), embedded into the binary
icons:
	go run ./tools/genicons internal/web/assets

# Windows, cross-built from any OS (no cgo; the window uses WebView2, built into Windows 10 and 11):
# csviz.exe for the terminal (tui, serve, json, app) and csviz-app.exe, which opens the window with no console.
windows:
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags desktop,production -o bin/csviz.exe ./cmd/csviz
	GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -tags desktop,production -ldflags "-H windowsgui -X main.defaultCmd=app" -o bin/csviz-app.exe ./cmd/csviz

# Herdr mod: link herdr/csviz into Herdr's mods folder (needs csviz on PATH: make install)
HERDR_MODS ?= $(HOME)/.config/herdr-app/mods
mod:
	ln -sfn $(CURDIR)/herdr/csviz $(HERDR_MODS)/csviz
	herdr-app check $(HERDR_MODS)/csviz
