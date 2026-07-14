package main

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"testing"

	chipperpb "github.com/digital-dream-labs/api/go/chipperpb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// fakeIntentGraphStream stands in for the real gRPC bidirectional stream so we can
// unit-test receiveAudio without a network. It replays a fixed list of requests
// (then io.EOF) and records anything the handler sends back. Embedding the
// grpc.ServerStream interface satisfies the rest of the method set; those methods
// are nil and will panic if called, but receiveAudio only touches Recv.
type fakeIntentGraphStream struct {
	grpc.ServerStream
	reqs []*chipperpb.StreamingIntentGraphRequest
	pos  int
	sent []*chipperpb.IntentGraphResponse
	// termErr, if set, is returned once the requests run out instead of io.EOF —
	// used to simulate the robot aborting the RPC (context canceled).
	termErr error
}

func (f *fakeIntentGraphStream) Recv() (*chipperpb.StreamingIntentGraphRequest, error) {
	if f.pos >= len(f.reqs) {
		if f.termErr != nil {
			return nil, f.termErr
		}
		return nil, io.EOF
	}
	r := f.reqs[f.pos]
	f.pos++
	return r, nil
}

func (f *fakeIntentGraphStream) Send(r *chipperpb.IntentGraphResponse) error {
	f.sent = append(f.sent, r)
	return nil
}

// TestReceiveAudioConcatenatesUntilEOF drives the Learn-by-Doing loop: the robot
// sends several audio chunks then half-closes (Recv -> io.EOF). receiveAudio must
// stitch the chunks back into one buffer in order and surface the device id.
func TestReceiveAudioConcatenatesUntilEOF(t *testing.T) {
	stream := &fakeIntentGraphStream{reqs: []*chipperpb.StreamingIntentGraphRequest{
		{DeviceId: "vic-00e20100", InputAudio: []byte{0x01, 0x02, 0x03}},
		{InputAudio: []byte{0x04, 0x05}},
		{InputAudio: []byte{0x06}},
	}}

	audio, deviceID, err := receiveAudio(stream)
	if err != nil {
		t.Fatalf("receiveAudio returned error: %v", err)
	}
	if want := []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06}; !bytes.Equal(audio, want) {
		t.Fatalf("audio = %v, want %v", audio, want)
	}
	if deviceID != "vic-00e20100" {
		t.Fatalf("deviceID = %q, want %q", deviceID, "vic-00e20100")
	}
}

// TestReceiveAudioEmptyStream: a stream that closes immediately yields no audio and
// no error — the loop's exit condition is io.EOF, not "got at least one message".
func TestReceiveAudioEmptyStream(t *testing.T) {
	stream := &fakeIntentGraphStream{}
	audio, _, err := receiveAudio(stream)
	if err != nil {
		t.Fatalf("receiveAudio returned error: %v", err)
	}
	if len(audio) != 0 {
		t.Fatalf("audio = %v, want empty", audio)
	}
}

// TestReceiveAudioCanceledIsNotAnError: the robot aborting the RPC mid-utterance
// (gRPC codes.Canceled) is a hangup, not a failure — receiveAudio should return the
// audio captured before the abort with no error, so a partial utterance is salvaged.
func TestReceiveAudioCanceledIsNotAnError(t *testing.T) {
	stream := &fakeIntentGraphStream{
		reqs: []*chipperpb.StreamingIntentGraphRequest{
			{DeviceId: "vic-00e20100", InputAudio: []byte{0xAA, 0xBB}},
			{InputAudio: []byte{0xCC}},
		},
		termErr: status.Error(codes.Canceled, "context canceled"),
	}

	audio, deviceID, err := receiveAudio(stream)
	if err != nil {
		t.Fatalf("receiveAudio returned error on cancel: %v", err)
	}
	if want := []byte{0xAA, 0xBB, 0xCC}; !bytes.Equal(audio, want) {
		t.Fatalf("audio = %v, want %v (audio before the abort should survive)", audio, want)
	}
	if deviceID != "vic-00e20100" {
		t.Fatalf("deviceID = %q, want %q", deviceID, "vic-00e20100")
	}
}

// TestReplyWithAnswer checks we send exactly one final knowledge-graph response that
// carries the LLM answer as spoken text. The robot reads one is_final message and
// discards everything else, so getting these fields right is the whole round-trip:
// IsFinal must be true, ResponseType must be KNOWLEDGE_GRAPH, and SpokenText must be
// the answer the robot will say aloud.
func TestReplyWithAnswer(t *testing.T) {
	stream := &fakeIntentGraphStream{}
	err := replyWithAnswer(stream, "what is vector", "Vector is a small robot.", "vic-00e20100")
	if err != nil {
		t.Fatalf("replyWithAnswer: %v", err)
	}
	if len(stream.sent) != 1 {
		t.Fatalf("sent %d responses, want exactly 1 (robot reads one final message)", len(stream.sent))
	}
	got := stream.sent[0]
	if !got.GetIsFinal() {
		t.Error("IsFinal = false, want true (robot ignores non-final messages)")
	}
	if got.GetResponseType() != chipperpb.IntentGraphMode_KNOWLEDGE_GRAPH {
		t.Errorf("ResponseType = %v, want KNOWLEDGE_GRAPH", got.GetResponseType())
	}
	if got.GetSpokenText() != "Vector is a small robot." {
		t.Errorf("SpokenText = %q, want the LLM answer", got.GetSpokenText())
	}
	if got.GetQueryText() != "what is vector" {
		t.Errorf("QueryText = %q, want the transcript", got.GetQueryText())
	}
	if got.GetDeviceId() != "vic-00e20100" {
		t.Errorf("DeviceId = %q, want the robot id echoed back", got.GetDeviceId())
	}
}

// TestWriteWAVHeader checks the file we save is a well-formed 16-bit mono WAV: the
// magic strings, the declared sample rate, and the data length must all line up
// with the PCM we handed in, or players render garbage.
func TestWriteWAVHeader(t *testing.T) {
	pcm := make([]byte, 640) // 320 samples
	path := filepath.Join(t.TempDir(), "out.wav")
	if err := writeWAV(path, pcm, 48000); err != nil {
		t.Fatalf("writeWAV: %v", err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	if len(b) != 44+len(pcm) {
		t.Fatalf("file size = %d, want %d", len(b), 44+len(pcm))
	}
	if string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" || string(b[12:16]) != "fmt " {
		t.Fatalf("bad WAV magic: %q %q %q", b[0:4], b[8:12], b[12:16])
	}
	if got := binary.LittleEndian.Uint32(b[24:28]); got != 48000 {
		t.Fatalf("sample rate = %d, want 48000", got)
	}
	if got := binary.LittleEndian.Uint16(b[22:24]); got != 1 {
		t.Fatalf("channels = %d, want 1 (mono)", got)
	}
	if got := binary.LittleEndian.Uint32(b[40:44]); int(got) != len(pcm) {
		t.Fatalf("data length = %d, want %d", got, len(pcm))
	}
}

// TestDecodeOggOpusSmoke feeds a real (tiny) Ogg-Opus file through the decoder and
// asserts it runs clean and produces some PCM. This is a pipeline smoke test, not
// an audio-quality check — the real quality bar is playing back a robot utterance.
func TestDecodeOggOpusSmoke(t *testing.T) {
	ogg, err := os.ReadFile(filepath.Join("testdata", "tiny.ogg"))
	if err != nil {
		t.Fatalf("read testdata: %v", err)
	}
	pcm, err := decodeOggOpus(ogg)
	if err != nil {
		t.Fatalf("decodeOggOpus: %v", err)
	}
	if len(pcm) == 0 {
		t.Fatal("decoded PCM is empty")
	}
	if len(pcm)%2 != 0 {
		t.Fatalf("PCM length %d is not a whole number of 16-bit samples", len(pcm))
	}
}
