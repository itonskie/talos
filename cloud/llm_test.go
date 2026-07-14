package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestOllamaGenerate spins up a stand-in Ollama server and checks the client sends a
// well-formed non-streaming request and returns the trimmed answer text.
func TestOllamaGenerate(t *testing.T) {
	var gotBody ollamaGenerateRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/generate" {
			t.Errorf("path = %q, want /api/generate", r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &gotBody); err != nil {
			t.Errorf("request body not JSON: %v", err)
		}
		// Leading/trailing whitespace must be trimmed by the client.
		w.Write([]byte(`{"response":"  Vector is a small robot.  ","done":true}`))
	}))
	defer srv.Close()

	c := newOllamaClient(srv.URL, "gpt-oss:20b", 0, 5*time.Second)
	answer, err := c.Generate(context.Background(), "What is Vector?")
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if answer != "Vector is a small robot." {
		t.Fatalf("answer = %q, want trimmed %q", answer, "Vector is a small robot.")
	}
	if gotBody.Model != "gpt-oss:20b" {
		t.Errorf("request model = %q, want gpt-oss:20b", gotBody.Model)
	}
	if gotBody.Prompt != "What is Vector?" {
		t.Errorf("request prompt = %q, want the prompt we passed", gotBody.Prompt)
	}
	if gotBody.Stream {
		t.Errorf("request stream = true, want false (we buffer the whole answer)")
	}
}

// TestOllamaGenerateHTTPError: a non-200 from Ollama is surfaced as an error, not a
// silent empty answer that the robot would then speak as nothing.
func TestOllamaGenerateHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "model not found", http.StatusNotFound)
	}))
	defer srv.Close()

	c := newOllamaClient(srv.URL, "missing-model", 0, 5*time.Second)
	if _, err := c.Generate(context.Background(), "hi"); err == nil {
		t.Fatal("expected an error on HTTP 404, got nil")
	}
}

// TestBuildPromptIncludesTranscript is the contract for the Learn-by-Doing task: the
// prompt sent to the model must be non-empty and must contain the user's words —
// otherwise the model has nothing to answer. It does not dictate the wording of your
// instruction, only that the transcript survives into the prompt.
func TestBuildPromptIncludesTranscript(t *testing.T) {
	transcript := "how tall is the eiffel tower"
	prompt := buildPrompt(transcript)
	if strings.TrimSpace(prompt) == "" {
		t.Fatal("buildPrompt returned an empty prompt")
	}
	if !strings.Contains(prompt, transcript) {
		t.Fatalf("prompt %q does not contain the transcript %q", prompt, transcript)
	}
}
