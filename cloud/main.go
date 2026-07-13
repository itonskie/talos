package main

import (
	"context"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"google.golang.org/grpc"
)

func main() {
	addr := flag.String("addr", ":443", "primary TLS listen address (chipper/voice)")
	addr2 := flag.String("addr-token", ":8084", "second TLS listen address for token + jdocs (escape-pod firmware dials these on :8084, not :443)")
	certPath := flag.String("cert", "certs/ep.crt", "path to the TLS certificate (PEM)")
	keyPath := flag.String("key", "certs/ep.key", "path to the TLS private key (PEM)")
	mdns := flag.Bool("mdns", true, "announce the service over mDNS")
	setupAddr := flag.String("setup-addr", "127.0.0.1:8080", "plain-HTTP listen address for the /setup onboarding page")
	setupDir := flag.String("setup-dir", "setup", "directory holding the /setup static page")
	jdocsFile := flag.String("jdocs-file", "jdocs.json", "file the jdocs document store persists to (so settings survive restarts)")
	audioDir := flag.String("audio-dir", "audio", "directory where received voice utterances are saved as .wav (\"\" = don't save)")
	flag.Parse()

	cert, err := loadKeyPair(*certPath, *keyPath)
	if err != nil {
		log.Fatalf("talos: %v", err)
	}

	cfg := newTLSConfig(cert)
	ln, err := listenTLS(*addr, cfg)
	if err != nil {
		log.Fatalf("talos: listen: %v", err)
	}
	defer ln.Close()
	log.Printf("talos cloud: TLS listening on %s (serving CN=%s)", ln.Addr(), serverName)

	// The escape-pod firmware dials the token + jdocs services on :8084 (only
	// chipper/voice is on :443), so serve gRPC there too — same cert, same
	// services. Verified from the robot's own log: it dialed <mac>:8084 for
	// jdocs and got connection refused because we only had :443 open.
	ln2, err := listenTLS(*addr2, cfg)
	if err != nil {
		log.Fatalf("talos: listen %s: %v", *addr2, err)
	}
	defer ln2.Close()
	log.Printf("talos cloud: TLS also listening on %s (token/jdocs)", ln2.Addr())

	if *mdns {
		if stop, err := announceMDNS(serverName, ln.Addr().(*net.TCPAddr).Port); err != nil {
			log.Printf("talos cloud: mDNS announce failed (continuing without it): %v", err)
		} else {
			defer stop()
			log.Printf("talos cloud: announced over mDNS")
		}
	}

	grpcServer := newGRPCServer(*jdocsFile, *audioDir)
	// One gRPC server can accept from several listeners; serve both ports.
	for _, l := range []net.Listener{ln, ln2} {
		l := l
		go func() {
			// Serve returns ErrServerStopped after GracefulStop; that's the normal
			// shutdown path, not an error worth shouting about.
			if err := grpcServer.Serve(l); err != nil && err != grpc.ErrServerStopped {
				log.Printf("talos cloud: grpc serve %s: %v", l.Addr(), err)
			}
		}()
	}
	log.Printf("talos cloud: gRPC serving (Token, Jdocs, Chipper) on :443 and :8084")

	// The onboarding page: a plain-HTTP static server, separate from the gRPC
	// :443 cloud door. Defaults to 127.0.0.1 so it is only reachable over an
	// SSH-forwarded localhost tunnel (a secure context, so Web Bluetooth works
	// with no TLS). ListenAndServe blocks, so it runs in its own goroutine.
	setupSrv := &http.Server{Addr: *setupAddr, Handler: newSetupHandler(*setupDir)}
	go func() {
		if err := setupSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Printf("talos cloud: setup serve: %v", err)
		}
	}()
	log.Printf("talos cloud: /setup page on http://%s/setup/", *setupAddr)

	// Block until Ctrl-C / SIGTERM, then the deferred cleanups run.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	log.Println("talos cloud: shutting down")
	grpcServer.GracefulStop()
	setupSrv.Shutdown(context.Background())
}
