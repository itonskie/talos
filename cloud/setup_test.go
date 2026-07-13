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
	// btnDiscoverVector is the "Pair with Vector" button the vendored engine
	// binds to — its presence proves we're serving the real onboarding page,
	// not a stray file.
	if !strings.Contains(string(body), "btnDiscoverVector") {
		t.Fatalf("served page missing the pair button (btnDiscoverVector); got %d bytes", len(body))
	}
}

// TestSetupSessionsStub drives the /sessions route the vendored engine POSTs to
// during "Activate" (doCloudLogin). The engine throws the response body away and
// then sends its hardcoded session token over BLE, so the route must answer a
// POST with success — that's what lets the flow reach the real authenticate step
// with no third-party call. It must ALSO be POST-only: the engine never GETs
// /sessions, and an endpoint that 200s every method is an accident, not a
// decision. (An empty Go handler returns 200 for *any* method, so the GET check
// is what forces a real implementation.)
func TestSetupSessionsStub(t *testing.T) {
	srv := httptest.NewServer(newSetupHandler("setup"))
	defer srv.Close()

	// The real path: a POST must succeed so doCloudLogin's promise resolves.
	resp, err := http.Post(srv.URL+"/sessions", "application/x-www-form-urlencoded",
		strings.NewReader("username=test&password=test"))
	if err != nil {
		t.Fatalf("POST /sessions: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		t.Fatalf("POST /sessions status = %d, want 2xx", resp.StatusCode)
	}

	// A GET is not part of the flow and should be refused, not silently 200'd.
	resp2, err := http.Get(srv.URL + "/sessions")
	if err != nil {
		t.Fatalf("GET /sessions: %v", err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET /sessions status = %d, want 405", resp2.StatusCode)
	}
}
