# Talos

A from-scratch replacement stack for the Anki Vector robot — building the mind, keeping the body.

## Status

Early design phase. See **[Issues](../../issues)** for the current roadmap, open questions, and design decisions. Issues are the source of truth; this README stays minimal.

## Where it runs

Talos runs on the home server **`minisforum-home`** (`192.168.1.103`, RTX 3090) in Docker Compose (`deploy/compose.yaml`): the Go cloud, a CUDA Whisper server, and the Python brain. The brain uses **Strata** (`qwen4-35b-a3b`) for the LLM and **SearXNG** for web search, both on the same server. The Mac is a dev machine only.

From the repo root on the Mac:

```
make deploy       # ship the code and (re)start Talos on the server
make logs         # follow the server logs
make status       # containers + GPU memory
make deploy-data  # copy certs, whisper model and jdocs state (skips files already there)
make server-setup # one-time root setup: GPU for Docker + firewall (asks for sudo)
make free-443     # one-time: take port 443 from Nginx Proxy Manager
```

Server layout: code in `/srv/stacks/talos`, machine state (certs, model, recordings, jdocs) in `/srv/data/talos`. The dashboard is at http://192.168.1.103:8081.

## Developing on the Mac

The `cloud/` Go server also runs on the Mac for development. It needs **Go**, the TLS key at `cloud/certs/ep.key` (not checked in), and **libopus + libopusfile** (`brew install opus opusfile pkg-config`).

```
make dev    # run locally, no sudo, mDNS OFF — /setup page at http://127.0.0.1:8080/setup/
make test   # Go test suite
make help   # list all targets
```

**Do not use `make run` / `make voice` on the Mac while the server runs Talos.** They announce `escapepod.local` over mDNS, and two machines claiming that name makes the robot pick one at random. For the same reason the Mac's Local Hostname must not be `escapepod`.

## Why "Talos"

Talos was the bronze automaton of Greek myth — Zeus's guardian of Crete, and the first "robot" in Western thought. A mechanical body with a mind of its own. That's the project: Vector's hardware, our software.

## Layout (planned)

`cloud/` has landed; the rest is anticipated:

- `deploy/` — Docker Compose stack and one-time server setup scripts for `minisforum-home`.
- `cloud/` — Go server. Replaces the Anki/DDL cloud endpoints Vector talks to. Also serves the `/setup` Bluetooth onboarding page.
- `brain/` — Python service. LLM, vision, memory, planning.
- `ondevice/` — Cross-compiled binaries that run on Vector itself (later phases).
- `notes/` — RE notes, protocol maps, disassembly annotations.

## References (external projects used only as reference, not forked)

- [wire-pod](https://github.com/kercre123/wire-pod) — community cloud-replacement server
- [vector-cloud](https://github.com/anki/vector-cloud) — Anki's open-sourced on-device cloud client
- [OSKR (Digital Dream Labs)](https://github.com/digital-dream-labs) — signed firmware that enables sideloading
