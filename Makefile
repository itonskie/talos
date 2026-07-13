# Talos — one-command run helpers.
#
# The Go server lives in cloud/ and reads its cert + setup page by RELATIVE path,
# so every recipe runs from that directory (cd cloud && ...).
#
# Two run modes, because the cloud door wants port 443 (which needs root) but the
# /setup page and day-to-day dev do not:
#   make dev  -> high ports, no sudo, mDNS off. For poking /setup in the browser.
#   make run  -> real :443 + mDNS (asks for sudo). For the actual robot test.

GODIR := cloud
# BIN builds to cloud/talos (gitignored). Keep this on its own line: a trailing
# inline comment would fold its leading spaces into the value.
BIN := talos
# AUDIODIR is where the voice pipeline drops captured utterances as .wav.
AUDIODIR := audio

# Default target: show what's available.
.DEFAULT_GOAL := help

.PHONY: help dev run voice play build test clean

help:
	@echo "Talos make targets:"
	@echo "  make dev    - run locally (cloud door :8443, /setup on http://127.0.0.1:8080/setup/), no sudo"
	@echo "  make run    - run for the robot test (:443 + mDNS as escapepod.local), needs sudo"
	@echo "  make voice  - run the robot test and capture voice to cloud/$(AUDIODIR)/*.wav, needs sudo"
	@echo "  make play   - play back the most recent captured utterance"
	@echo "  make build  - compile the server to cloud/$(BIN)"
	@echo "  make test   - run the Go test suite"
	@echo "  make clean  - remove the compiled binary"

# Dev mode: no privileged port, no mDNS announce (no robot involved). Open the
# onboarding page at http://127.0.0.1:8080/setup/ in Chrome.
dev:
	@echo "talos dev: /setup at http://127.0.0.1:8080/setup/  (Ctrl-C to stop)"
	cd $(GODIR) && go run . -addr=127.0.0.1:8443 -setup-addr=127.0.0.1:8080 -mdns=false

# Robot mode: bind :443 and announce escapepod.local over mDNS so the robot can
# reach Talos. Port 443 is privileged, so this needs sudo. Build first, then run
# the binary under sudo (cleaner than `sudo go run`, which would compile as root).
run: build
	@echo "talos run: binding :443 + mDNS (sudo). /setup at http://127.0.0.1:8080/setup/"
	cd $(GODIR) && sudo ./$(BIN)

# Voice test (ticket #21): same privileged :443 + mDNS as `run`, named for the
# job. The robot's speech is decoded to PCM and saved as cloud/audio/*.wav. Speak
# to Vector, Ctrl-C, then `make play` to hear it back. -audio-dir is the server
# default too, but we pass it explicitly so the target documents itself.
voice: build
	@echo "talos voice: :443 + mDNS (sudo). Speak to Vector, then Ctrl-C and run 'make play'."
	@echo "captures -> $(GODIR)/$(AUDIODIR)/utterance-*.wav"
	cd $(GODIR) && sudo ./$(BIN) -audio-dir=$(AUDIODIR)

# Play the newest capture. `ls -t` sorts newest-first; head -1 takes it. afplay is
# the built-in macOS player. Fails loudly if no capture exists yet.
play:
	@f="$$(ls -t $(GODIR)/$(AUDIODIR)/*.wav 2>/dev/null | head -1)"; \
	if [ -z "$$f" ]; then echo "no captures in $(GODIR)/$(AUDIODIR)/ yet — run 'make voice' first"; exit 1; fi; \
	echo "playing $$f"; afplay "$$f"

build:
	cd $(GODIR) && go build -o $(BIN) .

test:
	cd $(GODIR) && go test ./...

clean:
	rm -f $(GODIR)/$(BIN)
