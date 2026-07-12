---
name: talos-build
description: Implement one Talos ticket end-to-end using TDD and the Learn-by-Doing style (you scaffold, then hand the user the key design decision as a TODO(human)). Defaults to the earliest open, non-blocked ticket in the active phase; override by naming a ticket. Use to make implementation progress on Talos.
---

# talos-build

Implement a single Talos ticket. Talos is a **learning project**: you write the scaffolding and hand the user the one meaningful design decision to implement themselves. **No full automation, no ravens.** Shortcuts that skip the learning are an anti-goal (#9).

State convention: see the "Talos issue protocol" in `CLAUDE.local.md`.

## Resolve the target
- `gh auth switch --user itonskie` first.
- **No argument** → the earliest **open, non-`blocked`** `ticket` in the `active` phase (lowest issue number breaks ties).
- **Explicit argument** → that ticket.
- If every open ticket is `blocked`, report what each is waiting on and stop.

## Load context cheaply
Read the ticket issue and its parent phase issue (for Goal + Definition of done). Read only the code files the ticket touches. Do not slurp the whole repo — protect the context budget this workflow exists for.

## Implement (TDD)
1. Confirm the slice + "Done when" with the user in one line.
2. Write a failing test first where it makes sense.
3. Build the scaffolding around the core logic.
4. **Learn-by-Doing:** find the one meaningful design decision in this ticket, add a single `TODO(human)` in the code at that spot, and make the Learn-by-Doing request (per the output style). Then stop and wait for the user to implement it — take no further action until they do.
5. After their contribution: integrate it, make the tests pass, and share one insight connecting their code to the wider system.

## Close out
- Verify against the ticket's "Done when."
- Check the matching box in the parent phase issue's checklist.
- Close the ticket: `gh issue close <n> --repo itonskie/talos`.
- If closing this ticket unblocks others, remove their `blocked` label: `gh issue edit <n> --repo itonskie/talos --remove-label blocked`.

## Hand off
End by telling the user the next command: **`/talos-build`** for the next ticket, or **`/talos-orient`** to see the updated state.

## Rules
- Follow the Talos response style: plain English, define jargon on first use, Python analogies for Go (see the CLAUDE files).
- Commit only if the user asks. If so, branch first and commit as `itonskie` (the repo pins `user.email`).
