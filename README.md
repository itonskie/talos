# Talos

A from-scratch replacement stack for the Anki Vector robot — building the mind, keeping the body.

## Status

Early design phase. See **[Issues](../../issues)** for the current roadmap, open questions, and design decisions. Issues are the source of truth; this README stays minimal.

## Running locally

The `cloud/` Go server is runnable today. It needs:

- **Go**
- A local TLS key at `cloud/certs/ep.key` (not checked in)
- **libopus + libopusfile** for voice decoding (the cloud uses cgo to call them). On macOS: `brew install opus opusfile pkg-config`.

From the repo root:

```
make dev    # run locally, no sudo — /setup page at http://127.0.0.1:8080/setup/
make run    # robot mode: binds :443 + announces escapepod.local over mDNS (needs sudo)
make voice  # robot mode + capture voice to cloud/audio/*.wav (needs sudo)
make play   # play back the most recent captured utterance
make test   # Go test suite
make help   # list all targets
```

- **`make dev`** uses high ports (cloud door on `:8443`) and turns mDNS off, so no `sudo` and nothing is broadcast on the LAN. Use it to open the onboarding page in Chrome.
- **`make run`** binds port `443` (a privileged port, hence `sudo`) and announces `escapepod.local` so a real Vector can reach Talos. This is the mode for the robot onboarding test.

Docker is intentionally not used for local runs: Docker Desktop on macOS runs containers in a Linux VM whose mDNS announce never reaches the LAN, so a containerized Talos can't be discovered by the robot. Containerization is for the later Pi deployment, where host networking works.

## Why "Talos"

Talos was the bronze automaton of Greek myth — Zeus's guardian of Crete, and the first "robot" in Western thought. A mechanical body with a mind of its own. That's the project: Vector's hardware, our software.

## Layout (planned)

`cloud/` has landed; the rest is anticipated:

- `cloud/` — Go server. Replaces the Anki/DDL cloud endpoints Vector talks to. Also serves the `/setup` Bluetooth onboarding page.
- `brain/` — Python service. LLM, vision, memory, planning.
- `ondevice/` — Cross-compiled binaries that run on Vector itself (later phases).
- `notes/` — RE notes, protocol maps, disassembly annotations.

## References (external projects used only as reference, not forked)

- [wire-pod](https://github.com/kercre123/wire-pod) — community cloud-replacement server
- [vector-cloud](https://github.com/anki/vector-cloud) — Anki's open-sourced on-device cloud client
- [OSKR (Digital Dream Labs)](https://github.com/digital-dream-labs) — signed firmware that enables sideloading
