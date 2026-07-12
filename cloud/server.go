package main

import (
	"crypto/tls"
	"net"
)

// listenTLS opens a TLS listener on addr using the given config. addr is a
// standard Go "host:port" string; ":443" means "all interfaces, port 443" and
// "127.0.0.1:0" means "loopback, pick a free port" (handy for tests).
//
// gRPC serves *over* this listener. A *tls.Conn satisfies net.Conn, so the gRPC
// server reads already-decrypted HTTP/2 frames off it and never touches the
// encryption — the SNI/cert logic in newTLSConfig stays the single source of
// truth for TLS.
func listenTLS(addr string, cfg *tls.Config) (net.Listener, error) {
	return tls.Listen("tcp", addr, cfg)
}
