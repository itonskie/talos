package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// TestVoiceSegmentTrimsSilence is the failing test that drives frameIsSpeech: a
// buffer of silence, a loud "speech" burst, then silence. voiceSegment must report
// speech and trim to (roughly) the loud region — never clipping into it, but not
// returning the whole buffer either. With frameIsSpeech stubbed to false this
// fails; implementing the energy test makes it pass.
func TestVoiceSegmentTrimsSilence(t *testing.T) {
	const silenceFrames, speechFrames = 20, 20
	speechStart := silenceFrames * vadFrame
	speechEnd := (silenceFrames + speechFrames) * vadFrame

	pcm := make([]int16, 0, (silenceFrames*2+speechFrames)*vadFrame)
	for i := 0; i < silenceFrames*vadFrame; i++ {
		pcm = append(pcm, 0) // leading silence
	}
	for i := 0; i < speechFrames*vadFrame; i++ {
		// Loud alternating waveform: high energy and lots of zero-crossings, so it
		// reads as speech under either an energy or a zero-crossing test.
		if i%2 == 0 {
			pcm = append(pcm, 6000)
		} else {
			pcm = append(pcm, -6000)
		}
	}
	for i := 0; i < silenceFrames*vadFrame; i++ {
		pcm = append(pcm, 0) // trailing silence
	}

	start, end, hasSpeech := voiceSegment(pcm)
	if !hasSpeech {
		t.Fatal("voiceSegment found no speech in a loud burst (is frameIsSpeech implemented?)")
	}
	if start > speechStart {
		t.Fatalf("start %d clips into the speech (begins at %d)", start, speechStart)
	}
	if end < speechEnd {
		t.Fatalf("end %d clips the speech (ends at %d)", end, speechEnd)
	}
	if start == 0 && end == len(pcm) {
		t.Fatal("voiceSegment trimmed nothing — the surrounding silence should be cut")
	}
}

// TestResampleTo16k: 48 kHz -> 16 kHz is exactly 3:1, so 100 ms of input (4800
// samples) becomes 100 ms of output (1600 samples); 16 kHz passes through
// unchanged; a non-multiple rate is rejected rather than silently mangled.
func TestResampleTo16k(t *testing.T) {
	out, err := resampleTo16k(make([]int16, 4800), 48000)
	if err != nil {
		t.Fatalf("resampleTo16k(48k): %v", err)
	}
	if len(out) != 1600 {
		t.Fatalf("len = %d, want 1600", len(out))
	}

	pass, err := resampleTo16k(make([]int16, 800), 16000)
	if err != nil || len(pass) != 800 {
		t.Fatalf("16k passthrough: len=%d err=%v, want 800 samples, no error", len(pass), err)
	}

	if _, err := resampleTo16k(make([]int16, 800), 44100); err == nil {
		t.Fatal("expected an error for 44100 Hz (not a multiple of 16000)")
	}
}

// TestPCM16Roundtrip: bytes -> samples -> bytes must be lossless, since the WAV
// writer and the STT path pass PCM back and forth through both forms.
func TestPCM16Roundtrip(t *testing.T) {
	orig := []int16{0, 1, -1, 32767, -32768, 1234}
	got := bytesToPCM16(pcm16ToBytes(orig))
	if len(got) != len(orig) {
		t.Fatalf("len = %d, want %d", len(got), len(orig))
	}
	for i := range orig {
		if got[i] != orig[i] {
			t.Fatalf("sample %d = %d, want %d", i, got[i], orig[i])
		}
	}
}

// fakeTranscriber records whether it was called, so we can assert VAD gates silence
// before it ever reaches Whisper.
type fakeTranscriber struct {
	called bool
	ret    string
}

func (f *fakeTranscriber) Transcribe(ctx context.Context, pcm16k []int16) (string, error) {
	f.called = true
	return f.ret, nil
}

// TestTranscribeGatesSilence: a second of pure 48 kHz silence must not reach the
// transcriber — VAD should short-circuit it. Guards the "no phantom words on
// silence" property.
func TestTranscribeGatesSilence(t *testing.T) {
	ft := &fakeTranscriber{ret: "phantom"}
	s := newChipperServer("", ft, nil, nil, "")

	silence := make([]byte, chipperSampleRate*2) // 1 s of 16-bit mono silence
	got, err := s.transcribe(context.Background(), silence, chipperSampleRate)
	if err != nil {
		t.Fatalf("transcribe: %v", err)
	}
	if got != "" {
		t.Fatalf("got %q, want empty for silence", got)
	}
	if ft.called {
		t.Fatal("transcriber was called on silence; VAD should have gated it")
	}
}

// TestConnectWhisperServer drives connectWhisperServer: on the server, whisper runs
// in its own container, so the cloud must *attach* to an already-running
// whisper-server by URL instead of spawning one. A reachable URL returns a ready
// client pointed at it; an unreachable one returns an error once the timeout passes.
func TestConnectWhisperServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()

	ws, err := connectWhisperServer(srv.URL, time.Second)
	if err != nil {
		t.Fatalf("connect to live server: %v", err)
	}
	if ws.baseURL != srv.URL {
		t.Errorf("baseURL = %q, want %q", ws.baseURL, srv.URL)
	}
	if ws.cmd != nil {
		t.Errorf("attached server must not own a subprocess")
	}
	ws.Stop() // must be a no-op, not a panic, for an attached server

	if _, err := connectWhisperServer("http://127.0.0.1:1", 300*time.Millisecond); err == nil {
		t.Errorf("connect to dead URL: want error, got nil")
	}
}
