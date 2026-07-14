package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// The offline replay harness. It feeds pre-recorded WAV files straight through the
// shared pipeline core (chipperServer.process) — no robot, no wake word, no gRPC —
// so the cloud (what Phase 1 owns) can be measured on fixed inputs, repeatably.
//
// Why it exists: talking to the robot is an unreliable instrument. Vector's
// on-device wake word fires ~10% of the time and sometimes sends garbled audio, so
// "ask the same question 5 times" isn't reproducible. Recording each question once
// and replaying the recording removes the robot from the measurement loop entirely.

// readWAV parses a 16-bit mono PCM WAV and returns the raw PCM bytes plus its sample
// rate. It walks the RIFF chunks (rather than assuming a fixed 44-byte header) so
// files with extra chunks (LIST/INFO, common from recorders) still read. It rejects
// anything that isn't 16-bit mono, since that's all the pipeline handles.
func readWAV(path string) (pcm []byte, sampleRate int, err error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}
	if len(b) < 12 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, 0, fmt.Errorf("%s: not a RIFF/WAVE file", filepath.Base(path))
	}

	var rate, channels, bits int
	var data []byte
	// Chunks start after the 12-byte RIFF/WAVE header. Each is: 4-byte id, 4-byte
	// little-endian size, then that many bytes (padded to even length).
	for off := 12; off+8 <= len(b); {
		id := string(b[off : off+4])
		size := int(binary.LittleEndian.Uint32(b[off+4 : off+8]))
		body := off + 8
		if body+size > len(b) {
			size = len(b) - body // tolerate a truncated final chunk
		}
		switch id {
		case "fmt ":
			if size >= 16 {
				channels = int(binary.LittleEndian.Uint16(b[body+2 : body+4]))
				rate = int(binary.LittleEndian.Uint32(b[body+4 : body+8]))
				bits = int(binary.LittleEndian.Uint16(b[body+14 : body+16]))
			}
		case "data":
			data = b[body : body+size]
		}
		off = body + size
		if size%2 == 1 {
			off++ // chunks are word-aligned
		}
	}

	if data == nil {
		return nil, 0, fmt.Errorf("%s: no data chunk", filepath.Base(path))
	}
	if channels != 1 || bits != 16 {
		return nil, 0, fmt.Errorf("%s: need 16-bit mono, got %d-bit %d-channel — re-export as mono 16-bit PCM", filepath.Base(path), bits, channels)
	}
	return data, rate, nil
}

// percentileMs returns the p-th percentile (0..100) of a list of millisecond
// latencies, interpolating between the two nearest ranks. Mirrors the dashboard's
// percentile() so the offline numbers and the live numbers mean the same thing.
func percentileMs(vals []int64, p float64) int64 {
	if len(vals) == 0 {
		return 0
	}
	s := append([]int64(nil), vals...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	if len(s) == 1 {
		return s[0]
	}
	rank := (p / 100) * float64(len(s)-1)
	lo, hi := int(math.Floor(rank)), int(math.Ceil(rank))
	if lo == hi {
		return s[lo]
	}
	frac := rank - float64(lo)
	return int64(float64(s[lo])*(1-frac) + float64(s[hi])*frac)
}

// runReplay runs every *.wav in dir through the pipeline `trials` times and prints a
// per-question + overall report: the transcript, the answer, whether the pipeline
// produced an answer, and latency (median + p95). Correctness (is the answer right?)
// is left to the human reading the answer lines — the harness can't know Tokyo is
// the capital of Japan.
func runReplay(ctx context.Context, cs *chipperServer, dir string, trials int) error {
	files, err := filepath.Glob(filepath.Join(dir, "*.wav"))
	if err != nil {
		return err
	}
	sort.Strings(files)
	if len(files) == 0 {
		return fmt.Errorf("no .wav files in %s — record each question once (e.g. copy audio/utterance-NNN.wav here, named by question)", dir)
	}

	// Warm the model once on the first file so a cold first run doesn't skew the
	// numbers. The result is discarded.
	if pcm, rate, werr := readWAV(files[0]); werr == nil {
		log.Printf("replay: warming up on %s ...", filepath.Base(files[0]))
		wctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		cs.process(wctx, pcm, rate, newStageTimer(time.Now()))
		cancel()
	}

	var allLatencies []int64
	answered, totalRuns := 0, 0

	for _, f := range files {
		pcm, rate, rerr := readWAV(f)
		if rerr != nil {
			log.Printf("replay: skipping %v", rerr)
			continue
		}

		var lat []int64
		var last processResult
		for t := 0; t < trials; t++ {
			timer := newStageTimer(time.Now())
			cctx, cancel := context.WithTimeout(ctx, 60*time.Second)
			last = cs.process(cctx, pcm, rate, timer)
			cancel()
			lat = append(lat, timer.totalMillis())
			allLatencies = append(allLatencies, timer.totalMillis())
			totalRuns++
			if last.stage == "reply" {
				answered++
			}
		}

		name := strings.TrimSuffix(filepath.Base(f), ".wav")
		fmt.Printf("\n[%s]\n", name)
		fmt.Printf("  heard:   %q\n", last.transcript)
		fmt.Printf("  answer:  %q\n", last.answer)
		fmt.Printf("  outcome: %s\n", last.stage)
		fmt.Printf("  latency: median %dms  p95 %dms  (n=%d)\n", percentileMs(lat, 50), percentileMs(lat, 95), trials)
	}

	pct := 0.0
	if totalRuns > 0 {
		pct = 100 * float64(answered) / float64(totalRuns)
	}
	fmt.Printf("\n=== OVERALL (%d questions x %d trials = %d runs) ===\n", len(files), trials, totalRuns)
	fmt.Printf("answered:  %d/%d (%.0f%%)   [pipeline produced an answer — judge correctness by eye above]\n", answered, totalRuns, pct)
	fmt.Printf("latency:   median %dms  p95 %dms\n", percentileMs(allLatencies, 50), percentileMs(allLatencies, 95))
	fmt.Printf("\nBaseline to beat (wire-pod, issue #17): ~14%% correct, 20000-40000ms knowledge latency.\n")
	return nil
}
