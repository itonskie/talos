---
name: talos-tickets
description: Break a scoped Talos phase issue into tracer-bullet ticket sub-issues (thin end-to-end vertical slices, with dependencies and per-ticket learning objectives). Defaults to the active phase; override by naming a phase. Use when a phase is scoped and ready to decompose into actionable work.
---

# talos-tickets

Turn a scoped phase issue into **tracer-bullet tickets** — sub-issues that each cut end-to-end through the stack and produce something observable, sized for one focused session. (A tracer bullet is a thin slice that touches every layer, so you see it work before you build it out — the opposite of finishing one horizontal layer at a time.)

State convention: see the "Talos issue protocol" in `CLAUDE.local.md`.

## Resolve the target
- `gh auth switch --user itonskie` first.
- **No argument** → the phase issue with the `active` label. If it already has `ticket` sub-issues, confirm with the user before adding more.
- **Explicit argument** (e.g. "phase 3") → that phase.

## Read
Read the target phase issue in full — Goal, What ships, Task checklist, Definition of done, Open questions. Its checklist is the raw material.

## Design the tickets
Each ticket is a **vertical slice**, not a layer. Prefer "robot connects to Talos and gets one RPC answered" over "implement the TLS layer." For each, write:

- **Title** — imperative and specific (e.g. "Serve escapepod.local:443 with the inherited cert + mDNS").
- **Slice** — what works end-to-end once it's done.
- **Depends on** — other ticket numbers that must finish first. The first ticket depends on nothing.
- **Learning objective** — the one skill this slice teaches. Talos is a learning project (see #9); do not optimize this away.
- **Done when** — an observable check.

Honor the phase's own ordering and DoD, and the "no shortcuts that skip learning" ground rule in #9.

## Confirm, then create
1. Present the proposed ticket list (titles + one-line slice + deps) to the user. Adjust to their feedback before creating anything.
2. Create each as a sub-issue of the phase:
   - `gh issue create --repo itonskie/talos --title "..." --body "..." --label ticket --label phase-N`
   - Link it as a GitHub sub-issue of the parent phase where possible; otherwise reference the parent in the body ("Part of #N").
   - Add the `blocked` label to any ticket whose dependencies aren't closed yet.
3. Keep bodies in the Talos house style: plain English, define new jargon on first use, a short Terms note only if the ticket introduces terms not already defined in its phase.

## Hand off
End by telling the user the next command: **`/talos-build`** to implement the first unblocked ticket.
