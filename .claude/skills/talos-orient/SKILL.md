---
name: talos-orient
description: Bootstrap a fresh Talos conversation — read the GitHub issue state and report the active phase, ticket progress, and the single next command to run. Use at the start of any new Talos session, or when asked "where are we", "what's next", or "catch me up" on Talos.
---

# talos-orient

Orient a fresh conversation on Talos by reading state from GitHub issues. **Read-only — never writes.** This is the cheap launchpad you run first in a new session so the rest of the conversation starts with a small, sharp context.

The workflow state lives in issue labels (the "Talos issue protocol" in `CLAUDE.local.md`): the `active` label marks the current phase; `ticket` sub-issues are the work queue; `blocked` means waiting on a dependency.

## Steps

1. **Auth.** The repo is private to `itonskie`. Run `gh auth switch --user itonskie` before any `gh` call. If a `gh` command fails, it's almost always auth — re-check with `gh auth status`.

2. **Load state cheaply** — labels + titles, not full bodies:
   - `gh issue list --repo itonskie/talos --state all --limit 60 --json number,title,labels,state`
   - Find the phase issue carrying the `active` label → the current phase.
   - Find its tickets: `gh issue list --repo itonskie/talos --label ticket --state all --json number,title,labels,state`, matched to the active phase's `phase-N` label.
   - Read the **active phase issue body only** for its one-line Goal. Do not pull every issue body — that burns the budget this workflow exists to protect.

3. **Report concisely:**
   - **Active phase**: number, title, one-line goal.
   - **Ticket progress**: X open / Y closed, and which are `blocked` (and on what).
   - **Where we left off** + the **single next command**, decided by state:
     - Active phase has **no `ticket` sub-issues** → `/talos-tickets` (break it down).
     - **Open, non-blocked tickets exist** → `/talos-build` (implement the next one).
     - **All tickets closed** → phase done; suggest moving the `active` label to the next phase.
     - **No `active` phase anywhere** → suggest `/talos-scope` on the earliest unscoped phase.

4. Follow the Talos response style (plain English, define jargon — see the CLAUDE files). Keep it short: this is a launchpad, not a document.
