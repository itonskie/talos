# Talos cloud server — common tasks. Run `make help` for the list.
# Note: Makefile recipes must be indented with a TAB, not spaces.

BINARY := talos
MODEL  := models/ggml-large-v3-turbo.bin
MODEL_URL := https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-large-v3-turbo.bin

.PHONY: help build test vet run model clean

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

model: ## Download the whisper model if missing (large-v3-turbo, ~1.5GB)
	@test -f $(MODEL) || ( mkdir -p models && curl -L -o $(MODEL) $(MODEL_URL) )
	@echo "model ready: $(MODEL)"

clean: ## Remove the built binary
	rm -f $(BINARY)
