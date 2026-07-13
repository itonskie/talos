package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestSetupServesPage stands the setup handler up on a throwaway loopback port
// (httptest picks one) and fetches /setup/ the way a browser on the SSH-
// forwarded localhost tunnel would. It asserts the onboarding shell comes back
// with 200 and the stable page marker — the "Done when" for this slice: Talos
// serves its own /setup page over plain HTTP, separate from the gRPC :443 door.
func TestSetupServesPage(t *testing.T) {
	srv := httptest.NewServer(newSetupHandler("setup"))
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/setup/")
	if err != nil {
		t.Fatalf("GET /setup/: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /setup/ status = %d, want 200", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if !strings.Contains(string(body), "talos-setup-page") {
		t.Fatalf("served page missing the talos-setup-page marker; got %d bytes", len(body))
	}
}
