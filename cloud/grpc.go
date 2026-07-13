package main

import (
	jdocspb "github.com/digital-dream-labs/api/go/jdocspb"
	tokenpb "github.com/digital-dream-labs/api/go/tokenpb"
	"google.golang.org/grpc"
)

// newGRPCServer builds the gRPC server and registers every cloud service Talos
// speaks: Token (the auth handshake) and Jdocs (the per-robot document store).
// Chipper (voice) gets registered here in a later ticket. jdocsPath is where the
// document store persists to ("" = in-memory only, used by tests).
//
// No TLS credentials are attached: the listener we hand to Serve() is already a
// tls.Listener, so gRPC treats each connection as a plain net.Conn carrying
// HTTP/2. This is the "TLS on the outside, gRPC on the inside" split.
func newGRPCServer(jdocsPath string) *grpc.Server {
	s := grpc.NewServer()
	tokenpb.RegisterTokenServer(s, newTokenServer())
	jdocspb.RegisterJdocsServer(s, newJdocsServer(jdocsPath))
	return s
}
