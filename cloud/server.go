package main

import (
	"crypto/tls"
	"errors"
	"log"
	"net"
)

// listenTLS opens a TLS listener on addr using the given config. addr is a
// standard Go "host:port" string; ":443" means "all interfaces, port 443" and
// "127.0.0.1:0" means "loopback, pick a free port" (handy for tests).
func listenTLS(addr string, cfg *tls.Config) (net.Listener, error) {
	return tls.Listen("tcp", addr, cfg)
}

// acceptLoop accepts connections and, for now, just lets the TLS handshake
// happen and then closes them. Later tickets attach a real protocol handler
// (jdocs, the voice stream) here. Serving nothing is enough for this slice:
// `openssl s_client` only needs the handshake to complete to show the cert.
func acceptLoop(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			// A closed listener returns ErrClosed on shutdown; that's expected.
			if errors.Is(err, net.ErrClosed) {
				return
			}
			log.Printf("accept error: %v", err)
			continue
		}
		// Force the handshake now so a client that only probes the cert (like
		// `openssl s_client`) gets a completed handshake, then drop the conn.
		if tc, ok := conn.(*tls.Conn); ok {
			_ = tc.Handshake()
		}
		conn.Close()
	}
}
