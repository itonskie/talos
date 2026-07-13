package main

import (
	"log"
	"net/http"
)

// newSetupHandler builds the HTTP handler that serves the Bluetooth onboarding
// page — "the shell" — out of dir (the setup/ directory holding index.html and,
// later, the vendored rts-js engine).
//
// This is the second of Talos's "two doors" for onboarding: the up-close
// Bluetooth door, served as plain static files a browser loads. It is
// deliberately NOT the gRPC/TLS :443 cloud door — different port, plain HTTP, no
// TLS. It is reached over an SSH-forwarded localhost tunnel, which Chrome treats
// as a secure context, so Web Bluetooth works with no cert hassle.
func newSetupHandler(dir string) http.Handler {
	mux := http.NewServeMux()

	// FileServer serves a directory; StripPrefix chops "/setup/" off the URL
	// first so a request for /setup/index.html maps to dir/index.html, not
	// dir/setup/index.html. FileServer also auto-serves index.html when the
	// path ends in "/", which is why /setup/ returns the page.
	fs := http.FileServer(http.Dir(dir))
	handler := http.StripPrefix("/setup/", fs)
	mux.Handle("/setup/", handler)

	// The vendored engine POSTs here during "Activate" (doCloudLogin ->
	// accountEndpoints + "/sessions", and we retargeted accountEndpoints at
	// Talos). The engine discards the response, so this only has to answer with
	// success to let the flow reach the real authenticate step — with no call
	// to techshop82. This is what makes onboarding one Talos interface.
	mux.HandleFunc("/sessions", handleSessions)

	return mux
}

// handleSessions answers the onboarding engine's login POST. See the mux
// registration above for why it exists.
func handleSessions(w http.ResponseWriter, r *http.Request) {
	// Log so the terminal shows whether the engine's login step (doCloudLogin)
	// actually reached Talos, and with what method.
	log.Printf("setup: /sessions %s from %s", r.Method, r.RemoteAddr)

	// POST-only: the engine never GETs this, and an endpoint that 200s every
	// method is an accident, not a decision.
	if r.Method != http.MethodPost {
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	// The engine (doCloudLogin) discards the body and only checks for a 2xx, so
	// an empty JSON object is enough to resolve its promise and let authenticate
	// proceed — with no call to techshop82.
	w.WriteHeader(http.StatusOK)
	w.Write([]byte("{}"))
}
