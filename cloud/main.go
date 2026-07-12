package main

import (
	"flag"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"

	"google.golang.org/grpc"
)

func main() {
	addr := flag.String("addr", ":443", "TLS listen address (host:port)")
	certPath := flag.String("cert", "certs/ep.crt", "path to the TLS certificate (PEM)")
	keyPath := flag.String("key", "certs/ep.key", "path to the TLS private key (PEM)")
	mdns := flag.Bool("mdns", true, "announce the service over mDNS")
	flag.Parse()

	cert, err := loadKeyPair(*certPath, *keyPath)
	if err != nil {
		log.Fatalf("talos: %v", err)
	}

	ln, err := listenTLS(*addr, newTLSConfig(cert))
	if err != nil {
		log.Fatalf("talos: listen: %v", err)
	}
	defer ln.Close()
	log.Printf("talos cloud: TLS listening on %s (serving CN=%s)", ln.Addr(), serverName)

	if *mdns {
		if stop, err := announceMDNS(serverName, ln.Addr().(*net.TCPAddr).Port); err != nil {
			log.Printf("talos cloud: mDNS announce failed (continuing without it): %v", err)
		} else {
			defer stop()
			log.Printf("talos cloud: announced over mDNS")
		}
	}

	grpcServer := newGRPCServer()
	go func() {
		// Serve returns ErrServerStopped after GracefulStop; that's the normal
		// shutdown path, not an error worth shouting about.
		if err := grpcServer.Serve(ln); err != nil && err != grpc.ErrServerStopped {
			log.Printf("talos cloud: grpc serve: %v", err)
		}
	}()
	log.Printf("talos cloud: gRPC serving (Token)")

	// Block until Ctrl-C / SIGTERM, then the deferred cleanups run.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	log.Println("talos cloud: shutting down")
	grpcServer.GracefulStop()
}
