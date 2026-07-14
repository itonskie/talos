package main

import (
	"sync"
	"time"
)

// VoiceEvent is one finished utterance, as the dashboard sees it. The voice
// handler builds one of these at every exit path (success, no-speech, STT error,
// LLM error) and publishes it to the hub, which fans it out to every connected
// browser over a WebSocket.
//
// This is deliberately *raw*: per-stage timings and what happened, but no
// aggregation. The dashboard is the measurement instrument — it computes the two
// headline numbers (latency median/p95, success rate) from the stream of these.
// Keeping the server dumb keeps it hard to get wrong.
//
// The `json:"..."` tags control the field names in the JSON sent over the wire.
// Go convention is CapitalizedFields (exported so json can see them); the tags
// map them to the lowerCamelCase the TypeScript side expects.
type VoiceEvent struct {
	// Seq is a monotonic per-utterance counter so the dashboard can key rows and
	// spot a dropped event (a gap in the sequence).
	Seq int `json:"seq"`
	// UnixMillis is when the utterance finished, in milliseconds since the epoch.
	// A number, not a time string, so the browser can `new Date(unixMillis)` it.
	UnixMillis int64 `json:"unixMillis"`
	// DeviceID is the robot's ESN (electronic serial number) — which robot spoke.
	DeviceID string `json:"deviceId"`
	// Transcript is what Whisper heard ("" if VAD gated it as silence).
	Transcript string `json:"transcript"`
	// Answer is the LLM's spoken reply ("" if we never got that far).
	Answer string `json:"answer"`
	// Stages holds the per-stage latency in milliseconds: keys decode/stt/llm/send.
	// A map (Python dict) rather than fixed fields so a path that stops early (e.g.
	// no LLM call) simply omits the later stages instead of reporting a fake 0.
	Stages map[string]int64 `json:"stages"`
	// TotalMillis is end-of-speech -> reply, the headline latency for this utterance.
	TotalMillis int64 `json:"totalMillis"`
	// Stage names how far the pipeline got: "reply" (full success), "no_speech",
	// "stt_error", "llm_error". The dashboard turns this into success/failure — that
	// classification is the ticket's meaningful decision and lives on the TS side.
	Stage string `json:"stage"`
	// Err is a human-readable failure reason, "" on success. Shown in the event log.
	Err string `json:"err"`
}

// hub is the broadcaster: one goroutine owns the set of connected clients and fans
// every published VoiceEvent out to all of them. This is the standard Go pub/sub
// shape — think a message topic every browser subscribes to. Clients never touch
// each other's channels; they only talk to the hub over register/unregister/
// broadcast channels, so there are no locks around the client set.
//
// A late-joining browser also gets the recent history (the ring buffer) on connect,
// so the dashboard isn't blank until the next utterance.
type hub struct {
	register   chan *client
	unregister chan *client
	broadcast  chan VoiceEvent

	// clients is owned solely by the run() goroutine — never touched elsewhere.
	clients map[*client]bool

	// history is a small ring of the most recent events, guarded by its own mutex
	// because a newly-connected client's goroutine reads it outside run().
	mu      sync.Mutex
	history []VoiceEvent
	seq     int
}

// client is one connected browser: a buffered channel of events waiting to be
// written to its socket. Buffered so one slow browser doesn't stall the hub; if it
// overflows we drop that client rather than block everyone.
type client struct {
	send chan VoiceEvent
}

const historyLimit = 50 // how many recent events a fresh browser receives on connect

// newHub builds the hub. Call run() in a goroutine to start the broadcaster loop.
func newHub() *hub {
	return &hub{
		register:   make(chan *client),
		unregister: make(chan *client),
		broadcast:  make(chan VoiceEvent),
		clients:    make(map[*client]bool),
	}
}

// run is the broadcaster loop. It owns the client set: every mutation happens here,
// selected over the three channels, so no lock is needed for `clients`. Runs for the
// life of the process (start it once in a goroutine).
func (h *hub) run() {
	for {
		select {
		case c := <-h.register:
			h.clients[c] = true
		case c := <-h.unregister:
			if h.clients[c] {
				delete(h.clients, c)
				close(c.send)
			}
		case ev := <-h.broadcast:
			for c := range h.clients {
				select {
				case c.send <- ev:
				default:
					// Client's buffer is full (browser stalled). Drop it rather than
					// block the whole hub; the browser can reconnect.
					delete(h.clients, c)
					close(c.send)
				}
			}
		}
	}
}

// publish stamps an event with the next sequence number + timestamp, records it in
// history, and broadcasts it. Safe to call from the voice handler goroutine.
func (h *hub) publish(ev VoiceEvent, now time.Time) {
	h.mu.Lock()
	h.seq++
	ev.Seq = h.seq
	ev.UnixMillis = now.UnixMilli()
	h.history = append(h.history, ev)
	if len(h.history) > historyLimit {
		h.history = h.history[len(h.history)-historyLimit:]
	}
	h.mu.Unlock()

	h.broadcast <- ev
}

// snapshot returns a copy of the recent-event history for a freshly-connected
// browser. Copied under the lock so the caller can range over it safely.
func (h *hub) snapshot() []VoiceEvent {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]VoiceEvent, len(h.history))
	copy(out, h.history)
	return out
}
