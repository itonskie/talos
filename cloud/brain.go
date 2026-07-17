package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// brainClient is the Go cloud's client for the Python brain service. It implements
// LLMClient, so it drops straight into the voice pipeline in place of the old direct
// Ollama call: the pipeline still calls Generate(ctx, prompt) and gets back a spoken
// answer, but now the answer crosses an HTTP/JSON network hop to the Python brain
// instead of going to Ollama directly. The brain is where intelligence (model, skills,
// memory) will live; for this tracer it returns a stub string.
type brainClient struct {
	endpoint string       // base URL of the brain, e.g. "http://127.0.0.1:5005"
	http     *http.Client // reused across calls; carries the timeout
}

// newBrainClient builds a client pointed at endpoint (base URL, no trailing path).
// timeout caps a single request so a wedged brain can't hang the voice stream forever.
func newBrainClient(endpoint string, timeout time.Duration) *brainClient {
	return &brainClient{
		endpoint: strings.TrimRight(endpoint, "/"),
		http:     &http.Client{Timeout: timeout},
	}
}

// brainRequest is the JSON we POST to the brain. One field for now: the prompt the
// pipeline built from the transcript. A Go struct with json tags is like a Python
// dataclass whose fields serialize to those exact JSON keys — here {"prompt": "..."}.
type brainRequest struct {
	Prompt string `json:"prompt"`
}

// brainReply is the JSON the brain returns: {"reply": "..."} — the spoken answer text.
type brainReply struct {
	Reply string `json:"reply"`
}

// Generate sends prompt to the brain and returns its answer text. Same signature as
// the old ollamaClient.Generate, so the voice pipeline can't tell the difference.
func (c *brainClient) Generate(ctx context.Context, prompt string) (string, error) {
	body, err := json.Marshal(brainRequest{Prompt: prompt})
	if err != nil {
		return "", fmt.Errorf("marshal brain request: %w", err)
	}

	url := c.endpoint + "/generate"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("build brain request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		// The brain is UNREACHABLE — the Python process is down, the LAN hiccuped, or
		// the call timed out. Fail loud: return the wrapped error so the pipeline marks
		// the utterance llm_error and it surfaces in the logs/dashboard immediately,
		// rather than masking the outage behind a canned spoken line. (%w keeps the
		// underlying cause attached, like `raise ... from err` in Python.)
		return "", fmt.Errorf("call brain at %s: %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", fmt.Errorf("brain returned %s: %s", resp.Status, snippet)
	}

	var out brainReply
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", fmt.Errorf("decode brain response: %w", err)
	}
	return strings.TrimSpace(out.Reply), nil
}

// buildBrain returns a brainClient, or a nil LLMClient when no endpoint is set (so the
// pipeline still transcribes without a brain reachable). Mirrors the old buildLLM.
func buildBrain(endpoint string, timeout time.Duration) LLMClient {
	if endpoint == "" {
		return nil
	}
	return newBrainClient(endpoint, timeout)
}
