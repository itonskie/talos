package main

import "net/http"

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

	return mux
}
