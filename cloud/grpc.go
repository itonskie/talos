package main

import (
	chipperpb "github.com/digital-dream-labs/api/go/chipperpb"
	jdocspb "github.com/digital-dream-labs/api/go/jdocspb"
	tokenpb "github.com/digital-dream-labs/api/go/tokenpb"
	"google.golang.org/grpc"
)

// newGRPCServer builds the gRPC server and registers every cloud service Talos
// speaks: Token (the auth handshake), Jdocs (the per-robot document store), and
// Chipper (voice). jdocsPath is where the document store persists to ("" =
// in-memory only, used by tests); audioDir is where received voice utterances are
// saved as .wav ("" = don't save); tr is the speech-to-text backend ("" model =>
// nil, transcription disabled); llm turns transcripts into spoken answers (nil =>
// no reply is sent).
//
// No TLS credentials are attached: the listener we hand to Serve() is already a
// tls.Listener, so gRPC treats each connection as a plain net.Conn carrying
// HTTP/2. This is the "TLS on the outside, gRPC on the inside" split.
func newGRPCServer(jdocsPath, audioDir string, tr Transcriber, llm LLMClient, h *hub, replyOverride string) *grpc.Server {
	s := grpc.NewServer()
	tokenpb.RegisterTokenServer(s, newTokenServer())
	jdocspb.RegisterJdocsServer(s, newJdocsServer(jdocsPath))
	chipperpb.RegisterChipperGrpcServer(s, newChipperServer(audioDir, tr, llm, h, replyOverride))
	return s
}
