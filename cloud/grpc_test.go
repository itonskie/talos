package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"os"
	"testing"
	"time"

	tokenpb "github.com/digital-dream-labs/api/go/tokenpb"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

// TestAssociatePrimaryUserOverGRPC is the end-to-end proof for Milestone 1: it
// stands up the real gRPC server on the escape-pod TLS listener and calls
// AssociatePrimaryUser as a gRPC *client* — the same round trip the robot makes.
// The unit test checks the handler in isolation; this checks that a call
// actually routes through TLS + gRPC registration into that handler and comes
// back with a token.
func TestAssociatePrimaryUserOverGRPC(t *testing.T) {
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

	// Trust exactly the escape-pod cert and ask for its name via SNI, so the
	// TLS verify only succeeds if the server presents that cert.
	pemBytes, err := os.ReadFile(testCertPath)
	if err != nil {
		t.Fatalf("read cert: %v", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pemBytes) {
		t.Fatal("failed to add escape-pod cert to trust pool")
	}
	creds := credentials.NewTLS(&tls.Config{ServerName: serverName, RootCAs: roots})

	conn, err := grpc.NewClient(ln.Addr().String(), grpc.WithTransportCredentials(creds))
	if err != nil {
		t.Fatalf("grpc.NewClient: %v", err)
	}
	defer conn.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client := tokenpb.NewTokenClient(conn)
	resp, err := client.AssociatePrimaryUser(ctx, &tokenpb.AssociatePrimaryUserRequest{
		ClientName: "integration-test",
	})
	if err != nil {
		t.Fatalf("AssociatePrimaryUser RPC failed: %v", err)
	}
	if resp.GetData().GetToken() == "" {
		t.Fatal("RPC returned an empty JWT")
	}
}
