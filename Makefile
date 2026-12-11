# Talos — one-command run helpers.
#
# The Go server lives in cloud/ and reads its cert + setup page by RELATIVE path,
# so every recipe runs from that directory (cd cloud && ...).
#
# Two run modes, because the cloud door wants port 443 (which needs root) but the
# /setup page and day-to-day dev do not:
#   make dev  -> high ports, no sudo, mDNS off. For poking /setup in the browser.
#   make run  -> real :443 + mDNS (asks for sudo). For the actual robot test.

# macOS: the Command Line Tools linker cannot read the MacOSX27 SDK's .tbd stubs
# yet ("unknown architecture arm64e.x1"), so cgo links fail. Pin the 26.5 SDK when
# it is installed; Linux (the server's Docker build) never sees this.
SDK265 := /Library/Developer/CommandLineTools/SDKs/MacOSX26.5.sdk
ifneq ($(wildcard $(SDK265)),)
export SDKROOT ?= $(SDK265)
endif

GODIR := cloud
# BIN builds to cloud/talos (gitignored). Keep this on its own line: a trailing
# inline comment would fold its leading spaces into the value.
BIN := talos
# AUDIODIR is where the voice pipeline drops captured utterances as .wav.
AUDIODIR := audio

# Default target: show what's available.
.DEFAULT_GOAL := help

.PHONY: help dev run voice play build test clean deploy deploy-data server-setup free-443 logs status brain-bench

help:
	@echo "Talos make targets:"
	@echo "  make dev    - run locally (cloud door :8443, /setup on http://127.0.0.1:8080/setup/), no sudo"
	@echo "  make run    - run for the robot test (:443 + mDNS as escapepod.local), needs sudo"
	@echo "  make voice  - run the robot test and capture voice to cloud/$(AUDIODIR)/*.wav, needs sudo"
	@echo "  make play   - play back the most recent captured utterance"
	@echo "  make build  - compile the server to cloud/$(BIN)"
	@echo "  make test   - run the Go test suite"
	@echo "  make clean  - remove the compiled binary"
	@echo ""
	@echo "Home server ($(SERVER)):"
	@echo "  make server-setup - one-time: let Docker use the GPU (asks for sudo on the server)"
	@echo "  make free-443     - one-time: take port 443 from Nginx Proxy Manager"
	@echo "  make deploy-data  - copy certs, whisper model and jdocs state (skips files already there)"
	@echo "  make deploy       - ship the code and (re)start Talos"
	@echo "  make logs         - follow the Talos logs"
	@echo "  make status       - containers + GPU memory"
	@echo "  make brain-bench  - time 5 LLM answers from inside the brain container"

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

# ---- home server (minisforum-home) ----------------------------------------------
# Talos runs there in Docker Compose (deploy/compose.yaml). Code goes to $(STACK);
# machine state (certs, model, recordings, jdocs) lives in $(DATA), outside the repo.
SERVER := minisforum-home
STACK  := /srv/stacks/talos
DATA   := /srv/data/talos
WHISPER_MODEL := ggml-large-v3-turbo.bin

# rsync keeps excluded paths on the server even with --delete, so recordings or
# models never get wiped by a deploy.
RSYNC_EXCLUDES := --exclude models/ --exclude audio/ --exclude certs/ \
	--exclude node_modules/ --exclude __pycache__/ --exclude jdocs.json \
	--exclude /cloud/talos --exclude /cloud/cloud

deploy:
	cd $(GODIR) && $(MAKE) dash-build
	rsync -az --delete $(RSYNC_EXCLUDES) cloud brain deploy $(SERVER):$(STACK)/
	ssh $(SERVER) 'cd $(STACK)/deploy && docker compose up -d --build && docker compose ps'

deploy-data:
	ssh $(SERVER) 'mkdir -p $(DATA)/certs $(DATA)/models $(DATA)/audio $(DATA)/state'
	rsync -av --ignore-existing $(GODIR)/certs/ $(SERVER):$(DATA)/certs/
	rsync -av --ignore-existing --progress $(GODIR)/models/$(WHISPER_MODEL) $(SERVER):$(DATA)/models/
	rsync -av --ignore-existing $(GODIR)/jdocs.json $(SERVER):$(DATA)/state/jdocs.json

# Needs a terminal for the sudo password prompt: ssh -t allocates one.
server-setup:
	scp deploy/server-setup.sh $(SERVER):/tmp/talos-server-setup.sh
	ssh -t $(SERVER) 'sudo bash /tmp/talos-server-setup.sh'

free-443:
	rsync -az deploy $(SERVER):$(STACK)/
	ssh $(SERVER) 'bash $(STACK)/deploy/free-443.sh'

logs:
	ssh $(SERVER) 'cd $(STACK)/deploy && docker compose logs -f --tail=100'

status:
	ssh $(SERVER) 'cd $(STACK)/deploy && docker compose ps; nvidia-smi --query-gpu=memory.used,memory.total --format=csv'

# Latency check for the brain's LLM call (ticket #28), run where the brain runs.
brain-bench:
	ssh $(SERVER) 'cd $(STACK)/deploy && docker compose exec brain python bench.py'
