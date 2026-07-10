# Talos

A from-scratch replacement stack for the Anki Vector robot — building the mind, keeping the body.

## Status

Early design phase. See **[Issues](../../issues)** for the current roadmap, open questions, and design decisions. Issues are the source of truth; this README stays minimal.

## Why "Talos"

Talos was the bronze automaton of Greek myth — Zeus's guardian of Crete, and the first "robot" in Western thought. A mechanical body with a mind of its own. That's the project: Vector's hardware, our software.

## Layout (planned)

Nothing here yet. Anticipated top-level structure once code lands:

- `cloud/` — Go server. Replaces the Anki/DDL cloud endpoints Vector talks to.
- `brain/` — Python service. LLM, vision, memory, planning.
- `ondevice/` — Cross-compiled binaries that run on Vector itself (later phases).
- `notes/` — RE notes, protocol maps, disassembly annotations.

## References (external projects used only as reference, not forked)

- [wire-pod](https://github.com/kercre123/wire-pod) — community cloud-replacement server
- [vector-cloud](https://github.com/anki/vector-cloud) — Anki's open-sourced on-device cloud client
- [OSKR (Digital Dream Labs)](https://github.com/digital-dream-labs) — signed firmware that enables sideloading
