package main

import (
	"crypto/tls"
	"fmt"
)

// serverName is the one hostname Talos answers for right now. The inherited
// escape-pod cert has this as its CN and Subject Alternative Name, and the
// robot's firmware already trusts it.
const serverName = "escapepod.local"

// loadKeyPair reads the inherited escape-pod cert + private key off disk and
// parses them into a usable TLS certificate. tls.LoadX509KeyPair does the PEM
// decoding and checks that the key matches the cert.
func loadKeyPair(certPath, keyPath string) (tls.Certificate, error) {
	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return tls.Certificate{}, fmt.Errorf("load key pair (%s, %s): %w", certPath, keyPath, err)
	}
	return cert, nil
}

// newTLSConfig builds the TLS settings the listener uses. The interesting part
// is GetCertificate: Go invokes it once per incoming handshake, handing us the
// ClientHelloInfo — which carries the SNI hostname the client asked for in
// hello.ServerName. We return the certificate to present for that name.
//
// Using GetCertificate (instead of the simpler Certificates slice) makes the
// SNI decision explicit and gives us a single seam to log or reject unexpected
// names later.
func newTLSConfig(cert tls.Certificate) *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		// Advertise HTTP/2 via ALPN. gRPC runs on h2 and its client refuses to
		// talk to a server that didn't negotiate it in the TLS handshake.
		NextProtos: []string{"h2"},
		GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
			// Present our one cert when the client asked for the name we own,
			// or sent no SNI name at all. Refuse names we don't hold.
			if hello.ServerName == serverName || hello.ServerName == "" {
				return &cert, nil
			}
			return nil, fmt.Errorf("no certificate for SNI name %q", hello.ServerName)
		},
	}
}
