# Talos cloud server — common tasks. Run `make help` for the list.
# Note: Makefile recipes must be indented with a TAB, not spaces.

# macOS: the Command Line Tools linker cannot read the MacOSX27 SDK's .tbd stubs
# yet ("unknown architecture arm64e.x1"), so cgo links fail. Pin the 26.5 SDK when
# it is installed; Linux (the server's Docker build) never sees this.
SDK265 := /Library/Developer/CommandLineTools/SDKs/MacOSX26.5.sdk
ifneq ($(wildcard $(SDK265)),)
export SDKROOT ?= $(SDK265)
endif

BINARY := talos
MODEL  := models/ggml-large-v3-turbo.bin
MODEL_URL := https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-large-v3-turbo.bin

.PHONY: help build test vet run run-hello baseline model clean run-brain brain-test brain-roundtrip dash-install dash-dev dash-test dash-build

# Offline measurement: replay recorded question WAVs through the pipeline (no robot,
# no sudo). Put one 16-bit mono WAV per question in $(QSET), then `make baseline`.
QSET   ?= ../baseline/questions
TRIALS ?= 5

help: ## Show this help
	@grep -E '^[a-z-]+:.*?## ' $(MAKEFILE_LIST) | \
		awk 'BEGIN{FS=":.*?## "}{printf "  %-8s %s\n", $$1, $$2}'

build: ## Compile the server to ./talos
	go build -o $(BINARY) .

test: ## Run the full test suite
	go test ./...

vet: ## Static checks
	go vet ./...

run: build ## Build then run the server live (binds :443, needs sudo for the robot test)
	@# Resolve whisper-server's path in the user's PATH now, because sudo strips
	@# Homebrew's /opt/homebrew/bin and root wouldn't find it otherwise.
	sudo ./$(BINARY) --whisper-bin $(shell which whisper-server)

# Diagnostic run: reply to every question with a fixed string (no AI), so robot
# speech can be tested apart from AI latency/quality. Override the text with REPLY,
# e.g. make run-hello REPLY="This is a long sentence to see if Vector cuts it off."
REPLY ?= Hello.
run-hello: build ## Reply to every question with $(REPLY) (default "Hello."); pass REPLY="..." to change it
	sudo ./$(BINARY) --whisper-bin $(shell which whisper-server) --reply-override "$(REPLY)"

baseline: build ## Replay recorded questions in $(QSET) through Talos offline; print latency + answers (no robot)
	./$(BINARY) --whisper-bin $(shell which whisper-server) --replay $(QSET) --trials $(TRIALS)

# The Python brain lives one level up in ../brain and is stdlib-only (no venv/pip).
run-brain: ## Run the Python brain service (stub answers) on 127.0.0.1:5005
	python3 ../brain/app.py

brain-test: ## Run the Python brain's tests (stdlib unittest, no deps)
	cd ../brain && python3 -m unittest

# True offline round-trip: recorded question WAVs -> cloud pipeline -> Python brain ->
# spoken answer, all without the robot. Start the brain first: run `make run-brain` in
# another shell, then `make brain-roundtrip` here. (The cloud defaults to the brain at
# 127.0.0.1:5005, so replay routes through it automatically.)
brain-roundtrip: build ## Replay questions through cloud -> Python brain -> answer (needs 'make run-brain' running)
	./$(BINARY) --whisper-bin $(shell which whisper-server) --replay $(QSET) --trials 1

model: ## Download the whisper model if missing (large-v3-turbo, ~1.5GB)
	@test -f $(MODEL) || ( mkdir -p models && curl -L -o $(MODEL) $(MODEL_URL) )
	@echo "model ready: $(MODEL)"

clean: ## Remove the built binary
	rm -f $(BINARY)

dash-install: ## Install the dashboard's node dependencies
	cd dashboard && npm install

dash-dev: ## Run the dashboard dev server (hot reload) on :5173, proxying /ws to :8081
	cd dashboard && npm run dev

dash-test: ## Run the dashboard unit tests (vitest)
	cd dashboard && npm test

dash-build: ## Build the dashboard to dashboard/dist (served by the Go server in prod)
	cd dashboard && npm run build
