---
name: talos-scope
description: The front door of the Talos pipeline — research a phase, brainstorm the decisions with the user, then write the result straight into the phase issue (which is the phase's PRD). Defaults to the active phase; override by naming a phase. Use to turn a fresh discussion into a properly set-up issue.
---

# talos-scope

Take a phase from rough concept to a fully scoped issue. This is the repeatable version of a live scoping conversation: **research → brainstorm with the user → write the decisions into the phase issue.** In Talos the phase issue *is* the PRD, so there's no separate doc — scope writes straight into the issue.

State convention: see the "Talos issue protocol" in `CLAUDE.local.md`.

## Resolve the target
- `gh auth switch --user itonskie` first.
- **No argument** → the phase issue with the `active` label. If that phase already looks fully scoped, ask whether to re-scope it or move the `active` label to the next phase.
- **Explicit argument** (e.g. "phase 3") → that phase.

## 1. Ground it with research
Read the target phase issue and the References issue (#2). Then **fan out research agents** (web + the reference repos like `digital-dream-labs/vector-cloud`, `digital-dream-labs/api`, `kercre123/wire-pod`) to get concrete facts before opining. The goal is to *correct the issue's assumptions with evidence*, not to confirm them — surface anything the current draft gets wrong. Inspect the local machine (wire-pod install, configs, the robot) when it answers a question faster than guessing.

## 2. Brainstorm with the user
This step is a **conversation**, not a form. Surface the real forks in the road one at a time, recommend an option, and get the user's steer. Cover: the goal + success metric, what ships, the approach, prerequisites, dependencies, risks/unknowns, and what's explicitly out of scope. Follow the Talos response style — plain English, define jargon on first use, Python analogies for Go/systems (see the CLAUDE files). Do not dump every question at once.

## 3. Write it into the issues
1. Summarize what you'll capture and confirm with the user before writing.
2. Update the **phase issue** body (`gh issue edit N --repo itonskie/talos --body-file <file>`) in the house structure: Goal · why/motivation + success metric · Scope line (what it does NOT own) · Terms (only new jargon) · What ships · Prerequisites · Learning objectives · Task checklist · Open questions · Definition of done.
3. If the conversation surfaced durable facts about the robot/host/environment, update the **Environment snapshot (#1)** too (and add a dated row to its Changes log). If it affects a *later* phase, leave a short note on that phase's issue.
4. Keep the meta issue (#9) as a table of contents — don't bloat it.

## Rules
- Talos is a learning project (#9): frame the learning objective for the phase honestly and never scope the learning away.
- Issues are the source of truth. Don't create parallel docs.

## Hand off
End by telling the user the next command: **`/talos-grill`** to stress-test the freshly scoped phase before breaking it into tickets.
