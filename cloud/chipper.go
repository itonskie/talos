package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"

	chipperpb "github.com/digital-dream-labs/api/go/chipperpb"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	opus "gopkg.in/hraban/opus.v2"
)

// chipperSampleRate is the PCM rate we decode to and stamp into the WAV header.
// libopusfile (via op_read) always decodes to 48 kHz, so even though the robot
// *encodes* 16 kHz audio, our samples come out at 48 kHz. Writing any other number
// here plays the words back at the wrong speed.
const chipperSampleRate = 48000

// chipperServer implements chipperpb.ChipperGrpcServer — the robot's voice path.
// The live RPC on current firmware is the bidirectional stream StreamingIntentGraph:
// the robot streams microphone audio up (16 kHz mono Opus-in-Ogg, ~120 ms chunks),
// and normally we'd stream one final IntentResult back. This ticket only proves we
// receive + decode the audio, so we save a .wav and don't reply meaningfully yet
// (a real intent response lands in a later ticket).
//
// Embedding UnimplementedChipperGrpcServer gives every RPC we don't handle
// (TextIntent, StreamingKnowledgeGraph, ...) a default "unimplemented" reply, so we
// only fill in the one the robot actually uses.
type chipperServer struct {
	chipperpb.UnimplementedChipperGrpcServer

	audioDir string // where received utterances are written as .wav ("" = don't save)
	seq      int    // counter so successive utterances get distinct filenames
}

// newChipperServer builds the voice service. audioDir is created if missing; ""
// disables saving (used by tests that only exercise decode logic).
func newChipperServer(audioDir string) *chipperServer {
	if audioDir != "" {
		if err := os.MkdirAll(audioDir, 0o755); err != nil {
			log.Printf("chipper: could not create audio dir %s: %v", audioDir, err)
		}
	}
	return &chipperServer{audioDir: audioDir}
}

// StreamingIntentGraph handles one voice utterance end to end: receive the audio
// off the bidirectional stream, decode Opus-in-Ogg to raw PCM, and save a .wav we
// can play back. We deliberately do NOT send a meaningful IntentResult yet — the
// goal here is proving the audio arrives intact. Returning nil ends the RPC and
// closes the stream cleanly, which the robot tolerates.
func (s *chipperServer) StreamingIntentGraph(stream chipperpb.ChipperGrpc_StreamingIntentGraphServer) error {
	audio, deviceID, err := receiveAudio(stream)
	if err != nil {
		log.Printf("chipper: receiving audio failed: %v", err)
		return err
	}
	// An aborted stream (robot hung up early) can leave us with no audio; there's
	// nothing to decode, and it isn't an error.
	if len(audio) == 0 {
		log.Printf("chipper: no audio received from device=%q (utterance aborted before speech)", deviceID)
		return nil
	}
	log.Printf("chipper: received utterance from device=%q (%d bytes Opus-in-Ogg)", deviceID, len(audio))

	pcm, err := decodeOggOpus(audio)
	if err != nil {
		log.Printf("chipper: decoding Opus failed: %v", err)
		return err
	}
	log.Printf("chipper: decoded to %d bytes PCM (%d ms @ %d Hz mono)",
		len(pcm), len(pcm)/2*1000/chipperSampleRate, chipperSampleRate)

	if s.audioDir != "" {
		s.seq++
		path := filepath.Join(s.audioDir, fmt.Sprintf("utterance-%03d.wav", s.seq))
		if err := writeWAV(path, pcm, chipperSampleRate); err != nil {
			log.Printf("chipper: writing wav failed: %v", err)
			return err
		}
		log.Printf("chipper: saved %s — play it back to verify", path)
	}

	// No meaningful reply this ticket (see the type doc). Closing the stream is
	// enough to prove receive + decode work.
	return nil
}

// receiveAudio drains the robot's upstream audio from the bidirectional stream and
// returns the concatenated Opus-in-Ogg bytes plus the robot's device id. The robot
// half-closes its send direction at end of speech, which surfaces as Recv()
// returning io.EOF — the clean end-of-stream signal, not a failure.
func receiveAudio(stream chipperpb.ChipperGrpc_StreamingIntentGraphServer) (audio []byte, deviceID string, err error) {
	for {
		req, err := stream.Recv()
		if errors.Is(err, io.EOF) {
			break // clean end of speech: the robot half-closed its send side
		}
		if err != nil {
			// The robot can abort the RPC (voice session ended, or it was bumped
			// on/off the charger) by canceling the context instead of half-closing.
			// That's not our failure — stop the loop and hand back whatever audio we
			// captured before the abort, so a partial utterance still gets saved.
			if status.Code(err) == codes.Canceled || errors.Is(err, context.Canceled) {
				log.Printf("chipper: stream canceled by robot after %d bytes (aborted utterance)", len(audio))
				break
			}
			return nil, "", err
		}
		audio = append(audio, req.GetInputAudio()...)
		// Only the first message reliably carries the device id; don't let a
		// later empty value clobber a good one.
		if id := req.GetDeviceId(); id != "" {
			deviceID = id
		}
	}
	return audio, deviceID, nil
}

// decodeOggOpus turns one utterance of Opus-in-Ogg bytes into raw 16-bit
// little-endian mono PCM at chipperSampleRate. It uses libopusfile (via
// hraban/opus.v2's Stream), the reference decoder, which handles Ogg demuxing and
// every Opus packet-framing case — including the multi-frame SILK packets Vector
// sends that the pure-Go decoder couldn't parse. libopusfile always outputs 48 kHz.
func decodeOggOpus(oggData []byte) ([]byte, error) {
	stream, err := opus.NewStream(bytes.NewReader(oggData))
	if err != nil {
		return nil, fmt.Errorf("open opus stream: %w", err)
	}
	defer stream.Close()

	var pcm bytes.Buffer
	buf := make([]int16, 16000) // scratch: up to 1 s of mono samples per Read
	for {
		n, err := stream.Read(buf)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("decode opus stream: %w", err)
		}
		// n is samples this Read produced (mono => one int16 each). Append them as
		// little-endian bytes, which is what WAV wants.
		if err := binary.Write(&pcm, binary.LittleEndian, buf[:n]); err != nil {
			return nil, fmt.Errorf("buffer pcm: %w", err)
		}
	}
	return pcm.Bytes(), nil
}

// writeWAV saves 16-bit little-endian mono PCM as a canonical WAV file. A WAV is
// just a 44-byte header (RIFF/fmt/data chunks describing the format + sizes)
// followed by the raw samples — which is why we can hand-assemble it here without
// a library. sampleRate must match the rate the PCM was decoded at.
func writeWAV(path string, pcm []byte, sampleRate int) error {
	const (
		numChannels   = 1
		bitsPerSample = 16
	)
	byteRate := sampleRate * numChannels * bitsPerSample / 8
	blockAlign := numChannels * bitsPerSample / 8

	var buf bytes.Buffer
	// RIFF header
	buf.WriteString("RIFF")
	binary.Write(&buf, binary.LittleEndian, uint32(36+len(pcm))) // file size minus first 8 bytes
	buf.WriteString("WAVE")
	// fmt chunk
	buf.WriteString("fmt ")
	binary.Write(&buf, binary.LittleEndian, uint32(16)) // PCM fmt chunk size
	binary.Write(&buf, binary.LittleEndian, uint16(1))  // audio format 1 = PCM
	binary.Write(&buf, binary.LittleEndian, uint16(numChannels))
	binary.Write(&buf, binary.LittleEndian, uint32(sampleRate))
	binary.Write(&buf, binary.LittleEndian, uint32(byteRate))
	binary.Write(&buf, binary.LittleEndian, uint16(blockAlign))
	binary.Write(&buf, binary.LittleEndian, uint16(bitsPerSample))
	// data chunk
	buf.WriteString("data")
	binary.Write(&buf, binary.LittleEndian, uint32(len(pcm)))
	buf.Write(pcm)

	return os.WriteFile(path, buf.Bytes(), 0o644)
}
