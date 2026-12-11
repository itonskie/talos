package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"log"
	"math"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// whisperSampleRate is the only rate whisper.cpp accepts: 16 kHz mono. Our Opus
// decoder emits 48 kHz (see chipperSampleRate), so every utterance is downsampled
// to this rate before VAD and transcription.
const whisperSampleRate = 16000

// vadFrame is the voice-activity-detection analysis window, in samples at
// whisperSampleRate. 480 samples = 30 ms — the standard VAD frame: long enough for
// a stable energy estimate, short enough to pin speech start/stop tightly.
const vadFrame = 480 // 30 ms @ 16 kHz

// vadPad is how much audio (in whole vadFrames) we keep on each side of the
// detected speech, so soft word onsets and trailing consonants aren't clipped.
// 5 frames = 150 ms of guard on each end.
const vadPad = 5

// Transcriber turns one utterance of 16 kHz mono PCM into text. It's an interface
// so tests can swap in a fake and the pipeline stays runnable without the whisper
// binary or a model file present.
type Transcriber interface {
	Transcribe(ctx context.Context, pcm16k []int16) (string, error)
}

// transcribe runs the speech-to-text pipeline on one utterance of decoded PCM at
// sampleRate: resample to 16 kHz, trim to the spoken segment with VAD, then hand
// that to the Transcriber. Returns ("", nil) when STT is disabled or VAD finds no
// speech — silence must not reach Whisper, which hallucinates words onto it.
//
// sampleRate is passed in (not assumed) so the same pipeline serves the live robot
// path (48 kHz from the Opus decoder) and the offline --replay harness (whatever
// rate the recorded WAV is).
func (s *chipperServer) transcribe(ctx context.Context, pcm []byte, sampleRate int) (string, error) {
	if s.transcriber == nil {
		return "", nil // STT disabled (no model configured)
	}
	samples := bytesToPCM16(pcm)
	down, err := resampleTo16k(samples, sampleRate)
	if err != nil {
		return "", err
	}

	start, end, hasSpeech := voiceSegment(down)
	if !hasSpeech {
		return "", nil
	}
	return s.transcriber.Transcribe(ctx, down[start:end])
}

// voiceSegment scans 16 kHz mono PCM frame by frame and returns the [start,end)
// sample range covering the spoken utterance, trimming leading and trailing
// silence. hasSpeech is false when no frame looks like speech (pure silence or
// noise) — the caller skips Whisper in that case. It classifies each frame with
// frameIsSpeech.
func voiceSegment(pcm []int16) (start, end int, hasSpeech bool) {
	firstSpeech, lastSpeech := -1, -1
	for i := 0; i+vadFrame <= len(pcm); i += vadFrame {
		if frameIsSpeech(pcm[i : i+vadFrame]) {
			if firstSpeech < 0 {
				firstSpeech = i
			}
			lastSpeech = i + vadFrame
		}
	}
	if firstSpeech < 0 {
		return 0, 0, false
	}
	// Keep vadPad frames of guard on each side so soft onsets/tails survive, but
	// stay inside the buffer.
	start = firstSpeech - vadPad*vadFrame
	if start < 0 {
		start = 0
	}
	end = lastSpeech + vadPad*vadFrame
	if end > len(pcm) {
		end = len(pcm)
	}
	return start, end, true
}

// speechEnded reports whether 16 kHz mono pcm holds speech followed by at least
// minSilence of trailing silence, and the whole buffer is at least minAudio long.
// Returns false if the buffer is shorter than minAudio, or if no frame looks like
// speech (no speech yet — keep waiting).
func speechEnded(pcm []int16, minAudio, minSilence time.Duration) bool {
	// Duration of n samples at whisperSampleRate: n * time.Second / whisperSampleRate.
	// Short buffers can't end an utterance yet.
	if len(pcm)*int(time.Second/whisperSampleRate) < int(minAudio) {
		return false
	}

	// Walk whole frames, remembering where the last speech frame ended.
	lastSpeech := 0
	found := false
	for i := 0; i+vadFrame <= len(pcm); i += vadFrame {
		if frameIsSpeech(pcm[i : i+vadFrame]) {
			lastSpeech = i + vadFrame
			found = true
		}
	}
	if !found {
		return false
	}

	// Trailing silence = everything after the last speech frame.
	trailing := len(pcm) - lastSpeech
	return trailing*int(time.Second/whisperSampleRate) >= int(minSilence)
}

// frameIsSpeech reports whether one 30 ms frame (vadFrame samples) of 16 kHz mono
// audio holds speech rather than silence or faint background hiss. This is the
// core decision of voice-activity detection: get the bar too low and Whisper
// transcribes room tone into phantom words; too high and it clips quiet speech.
//
// It uses short-term RMS (root-mean-square) energy: square every sample, average,
// square-root. For 16-bit audio that ranges 0 (pure silence) to ~32000 (full
// scale). A quiet room floor sits in the low hundreds; conversational speech runs
// into the thousands, so the threshold below sits in that gap. Tune vadRMSThreshold
// against a real robot: raise it if room hiss produces phantom transcripts, lower
// it if quiet speech gets clipped.
func frameIsSpeech(frame []int16) bool {
	if len(frame) == 0 {
		return false
	}
	var sum float64
	for _, s := range frame {
		sum += float64(s) * float64(s)
	}
	rms := math.Sqrt(sum / float64(len(frame)))
	return rms > vadRMSThreshold
}

// vadRMSThreshold is the loudness cutoff (16-bit RMS) above which a frame counts as
// speech. 700 sits comfortably above typical room tone and below spoken words.
const vadRMSThreshold = 700

// resampleTo16k converts mono PCM at sampleRate down to the 16 kHz Whisper wants,
// by averaging each group of (sampleRate/16000) input samples into one output
// sample. Averaging is a cheap box low-pass filter: it attenuates the high
// frequencies that would otherwise alias — fold back as hiss — when the rate drops.
// Plain "keep every Nth sample" decimation skips that filter and adds noise VAD and
// Whisper dislike.
//
// It only handles rates that are a whole multiple of 16 kHz (16k passthrough, 32k,
// 48k) — enough for the robot (48k) and typical recordings. A rate like 44.1 kHz
// isn't an integer multiple and needs real interpolation we don't do; we error
// rather than silently mangle it.
func resampleTo16k(pcm []int16, sampleRate int) ([]int16, error) {
	if sampleRate == whisperSampleRate {
		return pcm, nil // already 16 kHz, nothing to do
	}
	if sampleRate <= 0 || sampleRate%whisperSampleRate != 0 {
		return nil, fmt.Errorf("unsupported sample rate %d Hz: need 16000 or a multiple of it (32000, 48000); re-export the audio as 16-bit mono at one of those rates", sampleRate)
	}
	factor := sampleRate / whisperSampleRate
	out := make([]int16, 0, len(pcm)/factor)
	for i := 0; i+factor <= len(pcm); i += factor {
		sum := 0
		for j := 0; j < factor; j++ {
			sum += int(pcm[i+j])
		}
		out = append(out, int16(sum/factor))
	}
	return out, nil
}

// bytesToPCM16 reinterprets a little-endian 16-bit PCM byte buffer as int16
// samples. decodeOggOpus hands us []byte (what the WAV writer wants); STT wants
// samples.
func bytesToPCM16(b []byte) []int16 {
	out := make([]int16, len(b)/2)
	for i := range out {
		out[i] = int16(binary.LittleEndian.Uint16(b[i*2:]))
	}
	return out
}

// pcm16ToBytes is the inverse: int16 samples back to a little-endian byte buffer,
// so we can feed VAD-trimmed samples to writeWAV.
func pcm16ToBytes(pcm []int16) []byte {
	b := make([]byte, len(pcm)*2)
	for i, s := range pcm {
		binary.LittleEndian.PutUint16(b[i*2:], uint16(s))
	}
	return b
}

// whisperServer supervises a resident whisper.cpp HTTP server (Homebrew's
// `whisper-server`, a Metal build) and talks to it over HTTP. Loading the model
// once and keeping it in memory removes the per-utterance model-load cost that made
// the old shell-out approach's first request take ~7 s — every request after
// startup hits an already-warm model, so a bigger, more accurate model (e.g.
// large-v3-turbo) stays affordable. It implements Transcriber.
type whisperServer struct {
	cmd     *exec.Cmd    // the whisper-server subprocess we own
	baseURL string       // e.g. http://127.0.0.1:8090
	client  *http.Client // reused across utterances
}

// startWhisperServer spawns whisper-server with the given model on host:port and
// blocks until it accepts connections. whisper-server loads the model *before* it
// opens the port, so a successful GET is a reliable "model is warm and ready"
// signal — we poll for that rather than guessing a fixed sleep. Returns (nil, nil)
// when model == "", which leaves STT disabled.
func startWhisperServer(bin, model, host string, port int) (*whisperServer, error) {
	if model == "" {
		return nil, nil
	}
	cmd := exec.Command(bin, "-m", model, "--host", host, "--port", strconv.Itoa(port))
	cmd.Stderr = os.Stderr // surface whisper-server's own load/progress logs in ours
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start whisper-server: %w", err)
	}
	ws := &whisperServer{
		cmd:     cmd,
		baseURL: fmt.Sprintf("http://%s:%d", host, port),
		client:  &http.Client{},
	}
	if err := ws.waitReady(120 * time.Second); err != nil {
		ws.Stop()
		return nil, err
	}
	return ws, nil
}

// connectWhisperServer attaches to a whisper-server someone else already runs (on
// the home server it lives in its own CUDA container) instead of spawning one. It
// still waits for the port to answer, because the container may be loading its
// model while the cloud starts. The returned server owns no subprocess, so Stop is
// a no-op.
func connectWhisperServer(url string, timeout time.Duration) (*whisperServer, error) {
	ws := &whisperServer{
		baseURL: strings.TrimRight(url, "/"),
		client:  &http.Client{},
	}
	if err := ws.waitReady(timeout); err != nil {
		return nil, err
	}
	return ws, nil
}

// waitReady polls the server root until it answers or the timeout elapses. A big
// model (large-v3-turbo is ~1.5 GB) can take many seconds to load into Metal the
// first time, so we allow a generous window.
func (ws *whisperServer) waitReady(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		resp, err := ws.client.Get(ws.baseURL + "/")
		if err == nil {
			resp.Body.Close()
			log.Printf("chipper: whisper-server ready at %s", ws.baseURL)
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return fmt.Errorf("whisper-server not ready within %s", timeout)
}

// Stop kills the whisper-server subprocess. Safe to call on a nil receiver so
// shutdown paths don't need to guard it.
func (ws *whisperServer) Stop() {
	if ws == nil || ws.cmd == nil || ws.cmd.Process == nil {
		return
	}
	ws.cmd.Process.Kill()
	ws.cmd.Wait()
}

// Transcribe uploads the utterance as a WAV to whisper-server's /inference endpoint
// and returns the recognized text. The endpoint takes multipart/form-data with a
// "file" field (the WAV) — the same shape as the OpenAI audio API — and, with
// response_format=text, replies with the bare transcript.
func (ws *whisperServer) Transcribe(ctx context.Context, pcm16k []int16) (string, error) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, err := mw.CreateFormFile("file", "utterance.wav")
	if err != nil {
		return "", err
	}
	if _, err := fw.Write(wavBytes(pcm16ToBytes(pcm16k), whisperSampleRate)); err != nil {
		return "", err
	}
	mw.WriteField("response_format", "text")
	mw.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ws.baseURL+"/inference", &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())

	resp, err := ws.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("whisper-server request: %w", err)
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("whisper-server status %d: %s", resp.StatusCode, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}
