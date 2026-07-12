package main

import (
	tokenpb "github.com/digital-dream-labs/api/go/tokenpb"
	"google.golang.org/grpc"
)

// newGRPCServer builds the gRPC server and registers every cloud service Talos
// speaks. Today that is only Token (the auth handshake); Jdocs and Chipper get
// registered here in later tickets.
//
// No TLS credentials are attached: the listener we hand to Serve() is already a
// tls.Listener, so gRPC treats each connection as a plain net.Conn carrying
// HTTP/2. This is the "TLS on the outside, gRPC on the inside" split.
func newGRPCServer() *grpc.Server {
	s := grpc.NewServer()
	tokenpb.RegisterTokenServer(s, newTokenServer())
	return s
}
