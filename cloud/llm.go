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

// LLMClient turns a user's transcribed question into a spoken-answer string. It's an
// interface (like a Python Protocol / ABC) so tests can swap in a fake and the voice
// pipeline stays runnable without a real model on the network.
type LLMClient interface {
	// Generate sends prompt to the model and returns the answer text.
	Generate(ctx context.Context, prompt string) (string, error)
}

// ollamaClient talks to an Ollama server's /api/generate endpoint. Ollama is the
// local model runner on the M4 Max (192.168.1.144); it exposes a plain HTTP+JSON API
// on port 11434. We use the non-streaming form (one request, one JSON response),
// which matches the robot's "one final answer" model exactly.
type ollamaClient struct {
	endpoint  string       // base URL, e.g. "http://192.168.1.144:11434"
	model     string       // model tag, e.g. "gpt-oss:20b"
	maxTokens int          // cap on answer length (num_predict); 0 = no cap
	http      *http.Client // reused across calls; carries the timeout
}

// newOllamaClient builds a client pointed at endpoint (base URL, no trailing path)
// using the named model. timeout caps a single generate call so a wedged model can't
// hang the voice stream forever. maxTokens caps how many tokens the model generates
// (0 = uncapped): the robot cuts off a spoken reply that arrives too late, and
// generation time scales with length, so a tight cap keeps the answer inside the
// robot's response window.
func newOllamaClient(endpoint, model string, maxTokens int, timeout time.Duration) *ollamaClient {
	return &ollamaClient{
		endpoint:  strings.TrimRight(endpoint, "/"),
		model:     model,
		maxTokens: maxTokens,
		http:      &http.Client{Timeout: timeout},
	}
}

// ollamaKeepAlive tells Ollama how long to keep the model resident in memory after a
// call. Without it Ollama unloads after 5 min idle, so the next utterance eats a
// ~3 s cold reload. Keeping it warm makes every answer the fast ~0.3 s path.
const ollamaKeepAlive = "30m"

// ollamaGenerateRequest is the JSON body for POST /api/generate. Stream:false makes
// Ollama buffer the whole answer and return it in one response instead of streaming
// tokens — simpler, and the robot can't speak partial words anyway.
type ollamaGenerateRequest struct {
	Model     string         `json:"model"`
	Prompt    string         `json:"prompt"`
	Stream    bool           `json:"stream"`
	KeepAlive string         `json:"keep_alive,omitempty"`
	Options   *ollamaOptions `json:"options,omitempty"`
}

// ollamaOptions carries per-call generation settings. NumPredict caps the number
// of tokens generated — the main latency lever for a short spoken answer. omitempty
// on the struct pointer means we send no "options" at all when uncapped.
type ollamaOptions struct {
	NumPredict int `json:"num_predict,omitempty"`
}

// ollamaGenerateResponse is the JSON Ollama returns for a non-streaming generate.
// We only need the answer text and the done flag; the struct ignores the timing and
// context fields Ollama also sends.
type ollamaGenerateResponse struct {
	Response string `json:"response"`
	Done     bool   `json:"done"`
}

// Generate POSTs the prompt to Ollama and returns the model's answer text.
func (c *ollamaClient) Generate(ctx context.Context, prompt string) (string, error) {
	var opts *ollamaOptions
	if c.maxTokens > 0 {
		opts = &ollamaOptions{NumPredict: c.maxTokens}
	}
	body, err := json.Marshal(ollamaGenerateRequest{
		Model:     c.model,
		Prompt:    prompt,
		Stream:    false,
		KeepAlive: ollamaKeepAlive,
		Options:   opts,
	})
	if err != nil {
		return "", fmt.Errorf("marshal ollama request: %w", err)
	}

	url := c.endpoint + "/api/generate"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("build ollama request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("call ollama at %s: %w", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return "", fmt.Errorf("ollama returned %s: %s", resp.Status, snippet)
	}

	var out ollamaGenerateResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", fmt.Errorf("decode ollama response: %w", err)
	}
	return strings.TrimSpace(out.Response), nil
}

// buildPrompt turns the raw transcript of what the user said into the prompt we send
// to the model.
//
// The instruction is shaped by Vector's hardware: the robot speaks whole utterances
// aloud with on-device text-to-speech and has no screen. So the answer must be short
// and plain — one or two spoken sentences, no markdown, no lists, no code — or it's
// unspeakable. We also give the model Vector's small-friendly-robot persona.
func buildPrompt(transcript string) string {
	return fmt.Sprintf(`You are Vector, a small helpful desk robot. You answer out loud through a speaker, so your reply is spoken, not read.

Rules:
- Answer in one or two short spoken sentences.
- Plain words only. No markdown, no bullet points, no lists, no code, no emoji.
- If you don't know, say so briefly.

User asked: %s

Your spoken answer:`, transcript)
}
