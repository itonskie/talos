package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestBrainGenerate stands up a stand-in brain server (httptest playing the Python
// brain) and checks the client POSTs a well-formed request to /generate and returns
// the trimmed reply text. This is the cloud -> brain -> cloud round-trip in one test.
func TestBrainGenerate(t *testing.T) {
	var gotBody brainRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/generate" {
			t.Errorf("path = %q, want /generate", r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &gotBody); err != nil {
			t.Errorf("request body not JSON: %v", err)
		}
		// Leading/trailing whitespace must be trimmed by the client.
		w.Write([]byte(`{"reply":"  Hello from the brain.  "}`))
	}))
	defer srv.Close()

	c := newBrainClient(srv.URL, 5*time.Second)
	answer, err := c.Generate(context.Background(), "what time is it")
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	if answer != "Hello from the brain." {
		t.Fatalf("answer = %q, want trimmed %q", answer, "Hello from the brain.")
	}
	if gotBody.Prompt != "what time is it" {
		t.Errorf("request prompt = %q, want the prompt we passed", gotBody.Prompt)
	}
}

// TestBrainGenerateHTTPError: a non-200 from the brain is surfaced as an error, not a
// silent empty answer the robot would then speak as nothing. (This is the brain-is-up
// -but-unhappy case; the brain-is-unreachable case is the Learn-by-Doing decision in
// brain.go.)
func TestBrainGenerateHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "brain boom", http.StatusInternalServerError)
	}))
	defer srv.Close()

	c := newBrainClient(srv.URL, 5*time.Second)
	if _, err := c.Generate(context.Background(), "hi"); err == nil {
		t.Fatal("expected an error on HTTP 500, got nil")
	}
}

// TestBrainGenerateUnreachable: when the brain process is down, Generate fails loud
// (returns an error) rather than a silent empty answer. We point the client at a port
// nobody is listening on to simulate the brain being offline.
func TestBrainGenerateUnreachable(t *testing.T) {
	// http://127.0.0.1:1 — port 1 is reserved and nothing listens there, so the dial
	// fails fast. A short timeout keeps the test snappy.
	c := newBrainClient("http://127.0.0.1:1", 1*time.Second)
	if _, err := c.Generate(context.Background(), "hi"); err == nil {
		t.Fatal("expected an error when the brain is unreachable, got nil")
	}
}
