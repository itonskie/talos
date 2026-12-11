package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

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
	whisperBin := flag.String("whisper-bin", "whisper-server", "path to the whisper.cpp HTTP server (Homebrew installs it as whisper-server)")
	whisperModel := flag.String("whisper-model", "models/ggml-large-v3-turbo.bin", "path to a ggml whisper model (\"\" = disable transcription)")
	whisperHost := flag.String("whisper-host", "127.0.0.1", "host the resident whisper-server binds to")
	whisperPort := flag.Int("whisper-port", 8090, "port for the resident whisper-server (kept off :8080, which the /setup page uses)")
	whisperURL := flag.String("whisper-url", "", "attach to an already-running whisper-server at this base URL instead of spawning one (used on the home server, where whisper runs in its own CUDA container)")
	brainEndpoint := flag.String("brain-endpoint", "http://127.0.0.1:5005", "base URL of the Python brain service that answers questions (\"\" = disable brain replies). The brain owns the model/skills/memory; the cloud is a thin forwarder.")
	llmTimeout := flag.Duration("llm-timeout", 60*time.Second, "max time for one brain answer before giving up")
	eosSilenceFlag := flag.Duration("eos-silence", 800*time.Millisecond, "silence after speech that ends an utterance early")
	eosMinAudioFlag := flag.Duration("eos-min-audio", 1500*time.Millisecond, "never end an utterance early before this much audio (protects a pause right after the wake word)")
	dashboardAddr := flag.String("dashboard-addr", "0.0.0.0:8081", "plain-HTTP listen address for the observability dashboard + its /ws WebSocket")
	dashboardDir := flag.String("dashboard-dir", "dashboard/dist", "directory holding the built dashboard (Vite `dist/`); empty serves only /ws")
	replyOverride := flag.String("reply-override", "", "diagnostic: if set, reply to every utterance with this exact text and skip the LLM")
	replayDir := flag.String("replay", "", "offline mode: run every .wav in this directory through the pipeline and print latency + answers, then exit (no robot, no listeners)")
	trials := flag.Int("trials", 5, "how many times to replay each file in --replay mode")
	flag.Parse()

	eosSilence = *eosSilenceFlag
	eosMinAudio = *eosMinAudioFlag

	// Build the pipeline dependencies (speech-to-text + LLM) first — they are shared
	// by both the live server and the offline --replay harness.
	transcriber, ws, err := buildTranscriber(*whisperURL, *whisperBin, *whisperModel, *whisperHost, *whisperPort)
	if err != nil {
		log.Fatalf("talos: whisper: %v", err)
	}
	defer ws.Stop()
	if transcriber != nil {
		log.Printf("talos cloud: speech-to-text enabled (whisper model %s)", *whisperModel)
	} else {
		log.Printf("talos cloud: speech-to-text disabled (no whisper model configured)")
	}

	llm := buildBrain(*brainEndpoint, *llmTimeout)
	if llm != nil {
		log.Printf("talos cloud: brain replies enabled (%s)", *brainEndpoint)
	} else {
		log.Printf("talos cloud: brain replies disabled (no endpoint configured)")
	}

	// --replay: offline measurement. Push recorded WAVs through the identical
	// pipeline core and exit — no TLS listeners, no robot, no sudo needed.
	if *replayDir != "" {
		cs := newChipperServer("", transcriber, llm, nil, *replyOverride)
		if err := runReplay(context.Background(), cs, *replayDir, *trials); err != nil {
			log.Fatalf("talos: replay: %v", err)
		}
		return
	}

	// ---- live server path ----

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

	// Ping the brain at startup: a round-trip health check of the cloud->brain hop,
	// and (later) a chance for the brain to warm its model so the first real question
	// doesn't eat a cold load. Fire-and-forget so startup isn't blocked if it's slow.
	if llm != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), *llmTimeout)
			defer cancel()
			if _, err := llm.Generate(ctx, "Say ready."); err != nil {
				log.Printf("talos cloud: brain warm-up/ping failed (first question may be slow): %v", err)
			} else {
				log.Printf("talos cloud: brain reachable (startup round-trip ok)")
			}
		}()
	}

	// The dashboard hub: one broadcaster goroutine fans each finished-utterance
	// event out to every connected browser. Start it before serving so the voice
	// handler always has somewhere to publish.
	dashHub := newHub()
	go dashHub.run()

	if *replyOverride != "" {
		log.Printf("talos cloud: reply-override active — every answer will be %q (LLM bypassed)", *replyOverride)
	}
	grpcServer := newGRPCServer(*jdocsFile, *audioDir, transcriber, llm, dashHub, *replyOverride)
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

	// The observability dashboard: the built React app + its /ws WebSocket, on its
	// own plain-HTTP port. Bound to 0.0.0.0 (unlike /setup's localhost) so you can
	// open it from another machine on the LAN while the robot talks to Talos.
	dashSrv := &http.Server{Addr: *dashboardAddr, Handler: newDashboardHandler(dashHub, *dashboardDir)}
	go func() {
		if err := dashSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Printf("talos cloud: dashboard serve: %v", err)
		}
	}()
	log.Printf("talos cloud: dashboard on http://%s/ (ws at /ws)", *dashboardAddr)

	// Block until Ctrl-C / SIGTERM, then the deferred cleanups run.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	<-sig
	log.Println("talos cloud: shutting down")
	grpcServer.GracefulStop()
	setupSrv.Shutdown(context.Background())
	dashSrv.Shutdown(context.Background())
}

// buildTranscriber starts the resident whisper-server and returns it as a
// Transcriber, plus the raw *whisperServer so the caller can Stop() it. When no
// model is configured, startWhisperServer returns a nil *whisperServer; we return a
// nil Transcriber *interface* in that case (not a typed-nil interface wrapping a nil
// pointer, which would be != nil and break the handler's `if transcriber == nil`).
func buildTranscriber(url, bin, model, host string, port int) (Transcriber, *whisperServer, error) {
	if url != "" {
		ws, err := connectWhisperServer(url, 120*time.Second)
		// Fail loudly rather than run deaf: under Docker's restart policy the cloud
		// exits, comes back, and attaches once whisper has loaded its model. (A nil
		// *whisperServer must not be returned as a Transcriber — the non-nil
		// interface would pass main's nil check and crash on first use.)
		if err != nil {
			return nil, nil, fmt.Errorf("attach to whisper at %s: %w", url, err)
		}
		return ws, ws, nil
	}
	ws, err := startWhisperServer(bin, model, host, port)
	if err != nil {
		return nil, nil, err
	}
	if ws == nil {
		return nil, nil, nil
	}
	return ws, ws, nil
}
