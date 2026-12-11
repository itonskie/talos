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

// End-of-speech detection: stop reading the robot's audio once the user has
// been silent this long after speaking (see speechEnded).
var (
	eosSilence  = 800 * time.Millisecond
	eosMinAudio = 1500 * time.Millisecond
)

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

	audioDir      string      // where received utterances are written as .wav ("" = don't save)
	seq           int         // counter so successive utterances get distinct filenames
	transcriber   Transcriber // speech-to-text backend (nil = STT disabled, e.g. before the model is downloaded)
	llm           LLMClient   // language model that turns the transcript into a spoken answer (nil = don't reply)
	hub           *hub        // fans finished-utterance events to the dashboard (nil = no dashboard)
	replyOverride string      // diagnostic: if set, reply with this exact text and skip the LLM
}

// newChipperServer builds the voice service. audioDir is created if missing; ""
// disables saving (used by tests that only exercise decode logic). tr is the
// speech-to-text backend; nil disables transcription (the pipeline still receives,
// decodes, and saves audio). llm turns the transcript into a spoken answer; nil
// disables the reply (used before an LLM endpoint is configured, and by tests).
func newChipperServer(audioDir string, tr Transcriber, llm LLMClient, h *hub, replyOverride string) *chipperServer {
	if audioDir != "" {
		if err := os.MkdirAll(audioDir, 0o755); err != nil {
			log.Printf("chipper: could not create audio dir %s: %v", audioDir, err)
		}
	}
	return &chipperServer{audioDir: audioDir, transcriber: tr, llm: llm, hub: h, replyOverride: replyOverride}
}

// emit publishes one finished-utterance event to the dashboard hub, if a hub is
// wired. stage names how far the pipeline got ("reply", "no_speech", "stt_error",
// "llm_error"); errMsg is a human-readable failure reason ("" on success). Called
// at every exit path of StreamingIntentGraph so the dashboard sees drops as clearly
// as successes — a silent drop is a reliability failure the ticket measures.
func (s *chipperServer) emit(deviceID, transcript, answer, stage, errMsg string, timer *stageTimer) {
	if s.hub == nil {
		return
	}
	s.hub.publish(VoiceEvent{
		DeviceID:    deviceID,
		Transcript:  transcript,
		Answer:      answer,
		Stages:      timer.stagesMillis(),
		TotalMillis: timer.totalMillis(),
		Stage:       stage,
		Err:         errMsg,
	}, time.Now())
}

// StreamingIntentGraph handles one voice utterance end to end: receive the audio off
// the bidirectional stream, decode Opus-in-Ogg to raw PCM, transcribe it, route the
// transcript to the LLM, and send exactly one is_final reply the robot speaks. Each
// stage is timestamped so our latency is attributable per-stage, not one black-box
// number. Returning nil ends the RPC and closes the stream cleanly.
func (s *chipperServer) StreamingIntentGraph(stream chipperpb.ChipperGrpc_StreamingIntentGraphServer) error {
	audio, deviceID, early, err := receiveAudio(stream, endOfSpeech)
	if err != nil {
		log.Printf("chipper: receiving audio failed: %v", err)
		return err
	}
	if early {
		log.Printf("chipper: end of speech detected after %d bytes — answering without waiting for the robot", len(audio))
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

	// Run the shared pipeline core (STT + LLM). Use a fresh context, NOT
	// stream.Context(): if the robot cancels the RPC (its own timeout), that
	// cancellation would propagate through exec.CommandContext and kill whisper-cli
	// mid-transcription. Decoupling lets the round-trip finish.
	pipeCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	res := s.process(pipeCtx, pcm, chipperSampleRate, timer)
	if res.transcript != "" {
		log.Printf("chipper: transcript: %q", res.transcript)
	}

	// Everything short of a ready answer is logged and reported, then the stream
	// closes cleanly (the robot re-arms). These are the ways an utterance falls
	// short — a silent drop matters as much as a win, so the dashboard sees each.
	switch res.stage {
	case "stt_error":
		log.Printf("chipper: transcription failed: %v", res.errMsg)
		s.emit(deviceID, "", "", "stt_error", res.errMsg, timer)
		return nil
	case "no_speech":
		log.Printf("chipper: no speech detected in utterance (VAD gated it)")
		s.emit(deviceID, "", "", "no_speech", "", timer)
		return nil
	case "no_llm":
		s.emit(deviceID, res.transcript, "", "no_llm", "", timer)
		return nil
	case "llm_error":
		log.Printf("chipper: LLM generation failed: %v", res.errMsg)
		s.emit(deviceID, res.transcript, "", "llm_error", res.errMsg, timer)
		return nil
	}

	// stage == "reply": we have an answer to speak. Deliver it on the stream.
	log.Printf("chipper: answer: %q", res.answer)
	if err := replyWithAnswer(stream, res.transcript, res.answer, deviceID); err != nil {
		log.Printf("chipper: sending reply failed: %v", err)
		s.emit(deviceID, res.transcript, res.answer, "send_error", err.Error(), timer)
		return err
	}
	timer.mark("send", time.Now())
	log.Printf("chipper: spoke answer to device=%q [%s]", deviceID, timer.summary())
	s.emit(deviceID, res.transcript, res.answer, "reply", "", timer)
	return nil
}

// processResult is what the shared pipeline core produces: the transcript, the
// answer to deliver (empty unless stage == "reply"), and how far it got. The caller
// delivers the answer — the live path sends it on the gRPC stream, the --replay
// harness just prints it — so this core has no transport in it.
type processResult struct {
	transcript string
	answer     string
	stage      string // "reply", "no_speech", "stt_error", "no_llm", "llm_error"
	errMsg     string // failure detail, "" unless a *_error stage
}

// process is the pipeline core shared by the live robot path and the --replay
// harness: decoded PCM at sampleRate in, an answer (or a reason it fell short) out.
// It marks the "stt" and (on a good transcript) "llm" stages on timer, but sends
// nothing anywhere — delivery is the caller's job. Keeping it transport-free is what
// lets the offline harness push recorded audio through the identical code path.
func (s *chipperServer) process(ctx context.Context, pcm []byte, sampleRate int, timer *stageTimer) processResult {
	transcript, err := s.transcribe(ctx, pcm, sampleRate)
	timer.mark("stt", time.Now())
	if err != nil {
		return processResult{stage: "stt_error", errMsg: err.Error()}
	}
	if transcript == "" {
		return processResult{stage: "no_speech"}
	}

	// The reply override (a diagnostic) short-circuits the LLM with a fixed string,
	// so a robot-side speech problem can be isolated from LLM latency or a bad answer.
	if s.replyOverride != "" {
		timer.mark("llm", time.Now()) // no LLM call; keeps the stage list shape consistent
		return processResult{transcript: transcript, answer: s.replyOverride, stage: "reply"}
	}

	// A transcript but no LLM configured: report what was heard, no answer.
	if s.llm == nil {
		return processResult{transcript: transcript, stage: "no_llm"}
	}

	answer, err := s.llm.Generate(ctx, buildPrompt(transcript))
	timer.mark("llm", time.Now())
	if err != nil {
		return processResult{transcript: transcript, stage: "llm_error", errMsg: err.Error()}
	}
	return processResult{transcript: transcript, answer: answer, stage: "reply"}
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
// returns the concatenated Opus-in-Ogg bytes, the robot's device id, and whether we
// stopped reading early. The robot half-closes its send direction at end of speech,
// which surfaces as Recv() returning io.EOF — the clean end-of-stream signal, not a
// failure.
//
// done (when non-nil) is called with the audio received so far after each chunk; if
// it returns true we stop reading and report early=true. That is end-of-speech
// detection: the robot keeps streaming until its own 6-second limit, so waiting for
// EOF would delay the answer past the point the robot can still speak it.
func receiveAudio(stream chipperpb.ChipperGrpc_StreamingIntentGraphServer, done func(audio []byte) bool) (audio []byte, deviceID string, early bool, err error) {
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
			return nil, "", false, err
		}
		audio = append(audio, req.GetInputAudio()...)
		// Only the first message reliably carries the device id; don't let a
		// later empty value clobber a good one.
		if id := req.GetDeviceId(); id != "" {
			deviceID = id
		}
		if done != nil && done(audio) {
			return audio, deviceID, true, nil
		}
	}
	return audio, deviceID, false, nil
}

// endOfSpeech reports whether the Opus-in-Ogg bytes received so far already hold a
// finished utterance: speech followed by enough trailing silence (see speechEnded).
// Any decode or resample error means "not yet" — a half-received Ogg page is normal
// mid-stream, so we just wait for more audio.
func endOfSpeech(ogg []byte) bool {
	pcm, err := decodeOggOpus(ogg)
	if err != nil {
		return false
	}
	pcm16k, err := resampleTo16k(bytesToPCM16(pcm), chipperSampleRate)
	if err != nil {
		return false
	}
	return speechEnded(pcm16k, eosMinAudio, eosSilence)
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
