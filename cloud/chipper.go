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
	"time"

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
// and we stream one final IntentGraphResponse back. Full round-trip: receive +
// decode the audio, transcribe it (Whisper), route the transcript to the local LLM,
// and send exactly one is_final knowledge-graph reply the robot speaks aloud.
//
// Embedding UnimplementedChipperGrpcServer gives every RPC we don't handle
// (TextIntent, StreamingKnowledgeGraph, ...) a default "unimplemented" reply, so we
// only fill in the one the robot actually uses.
type chipperServer struct {
	chipperpb.UnimplementedChipperGrpcServer

	audioDir    string      // where received utterances are written as .wav ("" = don't save)
	seq         int         // counter so successive utterances get distinct filenames
	transcriber Transcriber // speech-to-text backend (nil = STT disabled, e.g. before the model is downloaded)
	llm         LLMClient   // language model that turns the transcript into a spoken answer (nil = don't reply)
}

// newChipperServer builds the voice service. audioDir is created if missing; ""
// disables saving (used by tests that only exercise decode logic). tr is the
// speech-to-text backend; nil disables transcription (the pipeline still receives,
// decodes, and saves audio). llm turns the transcript into a spoken answer; nil
// disables the reply (used before an LLM endpoint is configured, and by tests).
func newChipperServer(audioDir string, tr Transcriber, llm LLMClient) *chipperServer {
	if audioDir != "" {
		if err := os.MkdirAll(audioDir, 0o755); err != nil {
			log.Printf("chipper: could not create audio dir %s: %v", audioDir, err)
		}
	}
	return &chipperServer{audioDir: audioDir, transcriber: tr, llm: llm}
}

// StreamingIntentGraph handles one voice utterance end to end: receive the audio off
// the bidirectional stream, decode Opus-in-Ogg to raw PCM, transcribe it, route the
// transcript to the LLM, and send exactly one is_final reply the robot speaks. Each
// stage is timestamped so our latency is attributable per-stage, not one black-box
// number. Returning nil ends the RPC and closes the stream cleanly.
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

	// Clock the pipeline from end-of-speech onward. The robot cares about
	// end-of-speech -> spoken answer; receive time is the robot talking, not our
	// latency, so timing starts here.
	timer := newStageTimer(time.Now())

	pcm, err := decodeOggOpus(audio)
	if err != nil {
		log.Printf("chipper: decoding Opus failed: %v", err)
		return err
	}
	timer.mark("decode", time.Now())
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

	// Speech-to-text: downsample, trim to the spoken segment with VAD, and run batch
	// Whisper. An STT error is logged but does not fail the RPC: losing the
	// transcript shouldn't tear down the voice stream.
	//
	// Use a fresh context, NOT stream.Context(): if the robot cancels the RPC (its
	// own timeout), that cancellation would propagate through exec.CommandContext and
	// kill whisper-cli mid-transcription. Decoupling lets the round-trip finish.
	pipeCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	transcript, err := s.transcribe(pipeCtx, pcm)
	timer.mark("stt", time.Now())
	switch {
	case err != nil:
		log.Printf("chipper: transcription failed: %v", err)
	case transcript == "":
		log.Printf("chipper: no speech detected in utterance (VAD gated it)")
	default:
		log.Printf("chipper: transcript: %q", transcript)
	}

	// Nothing to answer if we got no transcript, or if no LLM is configured. Close
	// the stream cleanly; the robot re-arms.
	if transcript == "" || s.llm == nil {
		return nil
	}

	// Route the transcript to the LLM and speak its answer back.
	answer, err := s.llm.Generate(pipeCtx, buildPrompt(transcript))
	timer.mark("llm", time.Now())
	if err != nil {
		log.Printf("chipper: LLM generation failed: %v", err)
		return nil // don't tear down the stream over an LLM hiccup
	}
	log.Printf("chipper: answer: %q", answer)

	if err := replyWithAnswer(stream, transcript, answer, deviceID); err != nil {
		log.Printf("chipper: sending reply failed: %v", err)
		return err
	}
	timer.mark("send", time.Now())
	log.Printf("chipper: spoke answer to device=%q [%s]", deviceID, timer.summary())
	return nil
}

// replyWithAnswer sends exactly one is_final IntentGraphResponse carrying the LLM's
// answer as spoken text. This is the knowledge-graph path: ResponseType
// KNOWLEDGE_GRAPH plus the Action sentinel "intent_knowledge_response_extend_bypass"
// tells Vector's firmware to speak SpokenText verbatim instead of running a fixed
// built-in intent. The robot reads this one message and ends its turn (it discards
// any non-final messages), so we send once and let the handler close the stream.
// Shape verified against wire-pod's KnowledgeGraphResponseIG.
func replyWithAnswer(stream chipperpb.ChipperGrpc_StreamingIntentGraphServer, transcript, answer, deviceID string) error {
	return stream.Send(&chipperpb.IntentGraphResponse{
		DeviceId:     deviceID,
		ResponseType: chipperpb.IntentGraphMode_KNOWLEDGE_GRAPH,
		IsFinal:      true,
		QueryText:    transcript,
		SpokenText:   answer,
		CommandType:  chipperpb.RobotMode_VOICE_COMMAND.String(),
		IntentResult: &chipperpb.IntentResult{
			QueryText: transcript,
			Action:    "intent_knowledge_response_extend_bypass",
		},
	})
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

// writeWAV saves 16-bit little-endian mono PCM as a canonical WAV file.
// sampleRate must match the rate the PCM was decoded at.
func writeWAV(path string, pcm []byte, sampleRate int) error {
	return os.WriteFile(path, wavBytes(pcm, sampleRate), 0o644)
}

// wavBytes builds a canonical WAV file in memory from 16-bit little-endian mono
// PCM. A WAV is just a 44-byte header (RIFF/fmt/data chunks describing the format +
// sizes) followed by the raw samples — which is why we can hand-assemble it without
// a library. Returning bytes (not writing a file) lets both the disk saver and the
// whisper HTTP upload share one builder.
func wavBytes(pcm []byte, sampleRate int) []byte {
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

	return buf.Bytes()
}
