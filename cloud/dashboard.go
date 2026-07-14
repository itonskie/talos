package main

import (
	"log"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
)

// upgrader turns a plain HTTP GET into a WebSocket connection (the "Upgrade"
// handshake). CheckOrigin returns true for everything: this dashboard is a local
// dev/LAN tool, not a public site, so we don't guard against cross-origin browsers.
var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

// newDashboardHandler serves the observability dashboard: the built React app as
// static files, plus the /ws WebSocket endpoint the page connects to for live
// events. dir is the built dashboard directory (dist/); "" serves only /ws (used
// before the front-end is built).
func newDashboardHandler(h *hub, dir string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		serveWS(h, w, r)
	})
	if dir != "" {
		mux.Handle("/", http.FileServer(http.Dir(dir)))
	}
	return mux
}

// serveWS upgrades one browser connection, registers it with the hub, sends the
// recent-event history so the page isn't blank, then writes every broadcast event
// to the socket until the browser goes away.
func serveWS(h *hub, w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("dashboard: websocket upgrade failed: %v", err)
		return
	}
	defer conn.Close()

	c := &client{send: make(chan VoiceEvent, 32)}
	h.register <- c
	defer func() { h.unregister <- c }()

	// Replay recent history first so a page that connects between utterances still
	// shows the last few. Sent before the live loop so ordering is preserved.
	for _, ev := range h.snapshot() {
		if err := conn.WriteJSON(ev); err != nil {
			return
		}
	}

	// A reader goroutine: we don't expect messages from the browser, but we must
	// drain the socket so gorilla surfaces close/ping frames — otherwise a closed
	// browser tab wouldn't unblock the writer. When ReadMessage errors (tab closed),
	// close the send channel path by signalling done.
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	for {
		select {
		case ev, ok := <-c.send:
			if !ok {
				return // hub dropped us
			}
			conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := conn.WriteJSON(ev); err != nil {
				return
			}
		case <-done:
			return // browser disconnected
		}
	}
}
