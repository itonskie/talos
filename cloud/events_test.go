package main

import (
	"testing"
	"time"
)

// TestHubBroadcast: a registered client receives a published event, and publish
// stamps a monotonic seq. This is the core of the dashboard feed — if a published
// utterance doesn't reach a connected browser, the instrument is blind.
func TestHubBroadcast(t *testing.T) {
	h := newHub()
	go h.run()

	c := &client{send: make(chan VoiceEvent, 4)}
	h.register <- c

	h.publish(VoiceEvent{Transcript: "hello", Stage: "reply"}, time.Now())

	select {
	case ev := <-c.send:
		if ev.Transcript != "hello" {
			t.Errorf("transcript = %q, want %q", ev.Transcript, "hello")
		}
		if ev.Seq != 1 {
			t.Errorf("seq = %d, want 1 (publish should stamp a monotonic sequence)", ev.Seq)
		}
		if ev.UnixMillis == 0 {
			t.Error("unixMillis not stamped by publish")
		}
	case <-time.After(time.Second):
		t.Fatal("published event never reached the registered client")
	}
}

// TestHubSnapshotHistory: a client that connects after events were published still
// gets the recent history, so the dashboard isn't blank between utterances.
func TestHubSnapshotHistory(t *testing.T) {
	h := newHub()
	go h.run()

	h.publish(VoiceEvent{Transcript: "first"}, time.Now())
	h.publish(VoiceEvent{Transcript: "second"}, time.Now())

	hist := h.snapshot()
	if len(hist) != 2 {
		t.Fatalf("snapshot len = %d, want 2", len(hist))
	}
	if hist[0].Transcript != "first" || hist[1].Transcript != "second" {
		t.Errorf("history out of order: %q then %q", hist[0].Transcript, hist[1].Transcript)
	}
	if hist[0].Seq != 1 || hist[1].Seq != 2 {
		t.Errorf("seqs = %d,%d, want 1,2", hist[0].Seq, hist[1].Seq)
	}
}
