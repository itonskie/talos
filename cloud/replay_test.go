package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestReadWAVRoundtrip: a WAV written by wavBytes reads back with the same sample
// rate and PCM payload — the harness and the saver agree on the format.
func TestReadWAVRoundtrip(t *testing.T) {
	pcm := pcm16ToBytes([]int16{0, 100, -100, 32767, -32768, 42})
	path := filepath.Join(t.TempDir(), "q.wav")
	if err := os.WriteFile(path, wavBytes(pcm, 16000), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}

	got, rate, err := readWAV(path)
	if err != nil {
		t.Fatalf("readWAV: %v", err)
	}
	if rate != 16000 {
		t.Errorf("rate = %d, want 16000", rate)
	}
	if len(got) != len(pcm) {
		t.Fatalf("pcm len = %d, want %d", len(got), len(pcm))
	}
	for i := range pcm {
		if got[i] != pcm[i] {
			t.Fatalf("byte %d = %d, want %d", i, got[i], pcm[i])
		}
	}
}

// TestReadWAVRejectsStereo: the pipeline only handles 16-bit mono, so a stereo file
// must be rejected with a clear error, not silently mis-read.
func TestReadWAVRejectsStereo(t *testing.T) {
	// Hand-build a minimal 2-channel WAV header + tiny data chunk.
	pcm := make([]byte, 8)
	b := wavBytes(pcm, 16000)
	b[22] = 2 // numChannels field -> 2 (stereo)
	path := filepath.Join(t.TempDir(), "stereo.wav")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, _, err := readWAV(path); err == nil {
		t.Fatal("expected an error for a stereo file")
	}
}

// TestPercentileMs: empty -> 0, median of an odd list, and p95 near the top.
func TestPercentileMs(t *testing.T) {
	if got := percentileMs(nil, 50); got != 0 {
		t.Errorf("empty = %d, want 0", got)
	}
	if got := percentileMs([]int64{10, 30, 20}, 50); got != 20 {
		t.Errorf("median = %d, want 20", got)
	}
	xs := make([]int64, 100)
	for i := range xs {
		xs[i] = int64(i + 1) // 1..100
	}
	if got := percentileMs(xs, 95); got < 95 || got > 96 {
		t.Errorf("p95 = %d, want ~95", got)
	}
}
