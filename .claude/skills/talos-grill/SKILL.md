---
name: talos-grill
description: Adversarially stress-test a scoped Talos phase issue — hunt gaps, hidden assumptions, unproven claims, and scope creep, then tighten the issue and update its Open Questions. Defaults to the active phase; override by naming a phase. Use after talos-scope, before breaking a phase into tickets.
---

# talos-grill

Harden a scoped phase issue by attacking it. The job is to find what's wrong, missing, or unproven **before** it becomes tickets and code — cheaper to fix a bad assumption in an issue than in a half-built server.

State convention: see the "Talos issue protocol" in `CLAUDE.local.md`.

## Resolve the target
- `gh auth switch --user itonskie` first.
- **No argument** → the phase issue with the `active` label.
- **Explicit argument** → that phase.

## 1. Read it fully
Read the target phase issue end to end — Goal, scope, what-ships, checklist, DoD, Open questions.

## 2. Attack it
Go looking for trouble, adversarially. Probe at least:
- **Hidden assumptions** — claims stated as fact that nobody verified. Where useful, spawn a research/skeptic agent to try to *refute* a claim (default to "unproven" until evidence lands). Today's example: the earlier draft's "stream TTS audio down" was simply false.
- **Missing prerequisites** — something the phase needs that isn't listed or isn't true yet (access, a cert, a dependency, a blocked upstream phase).
- **Scope creep / scope gaps** — work that's secretly two phases; or a stated deliverable with no path to "done."
- **Ordering + dependencies** — is the tracer-bullet actually the smallest first slice? Does anything depend on a later phase?
- **Undefined jargon** — terms used without a plain-English definition (violates the house style).
- **The success metric** — is "done" measurable, or a vibe?

Challenge the user on the weak spots — this is a conversation, and their answers resolve the doubts.

## 3. Resolve and update
For each finding, either **answer it** (and fold the answer into the issue) or **log it** as an Open Question with a one-line note on what would resolve it. Then update the phase issue (`gh issue edit`): tighten scope, correct wrong assumptions, sharpen the DoD, refresh Open Questions. Follow the Talos response style throughout.

## Hand off
End by telling the user the next command: **`/talos-tickets`** to break the hardened phase into tracer-bullet tickets.
