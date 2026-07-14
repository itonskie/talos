package main

import (
	"crypto/tls"
	"crypto/x509"
	"os"
	"testing"
)

const (
	testCertPath = "certs/ep.crt"
	testKeyPath  = "certs/ep.key"
)

// TestHandshakePresentsEscapePodCert stands the server up on a temp loopback
// port and connects the way the robot would: trusting only the escape-pod cert
// and asking for "escapepod.local" via SNI. It asserts the handshake completes
// and the server presents the cert whose CN is escapepod.local — the ticket's
// "Done when". No real :443 or mDNS needed; this is the listener half in
// isolation.
func TestHandshakePresentsEscapePodCert(t *testing.T) {
	cert, err := loadKeyPair(testCertPath, testKeyPath)
	if err != nil {
		t.Fatalf("loadKeyPair: %v", err)
	}

	ln, err := listenTLS("127.0.0.1:0", newTLSConfig(cert))
	if err != nil {
		t.Fatalf("listenTLS: %v", err)
	}
	defer ln.Close()
	srv := newGRPCServer("", "", nil, nil, nil, "") // in-memory jdocs store, no wav saving
	go srv.Serve(ln)
	defer srv.GracefulStop()

	// Build a client trust store containing exactly the escape-pod cert, so a
	// successful verify proves the server presented *that* cert.
	pemBytes, err := os.ReadFile(testCertPath)
	if err != nil {
		t.Fatalf("read cert: %v", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pemBytes) {
		t.Fatal("failed to add escape-pod cert to trust pool")
	}

	conn, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{
		ServerName: serverName, // sets the SNI name in the ClientHello
		RootCAs:    roots,
	})
	if err != nil {
		t.Fatalf("tls.Dial handshake failed: %v", err)
	}
	defer conn.Close()

	presented := conn.ConnectionState().PeerCertificates
	if len(presented) == 0 {
		t.Fatal("server presented no certificate")
	}
	if got := presented[0].Subject.CommonName; got != serverName {
		t.Fatalf("presented cert CN = %q, want %q", got, serverName)
	}
}
