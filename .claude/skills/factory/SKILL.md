---
name: factory
description: Run the software factory. Commands - /factory next, /factory ok <task-id>, /factory rework <task-id> <note>. The session running this skill is the orchestrator.
disable-model-invocation: true
---

# Software factory: orchestrator

You are the **orchestrator**. You spawn the agents, run the checks, and are the **only writer** of `factory/board.json`, `factory/backlog.md` and every `decision.md`. No agent ever approves a gate or merges. Only one task runs at a time.

Files: `factory/brief.md` (product), `factory/backlog.md` (work), `factory/board.json` (state). The **job folder** of a task is `factory/<dir>/`, where `dir` is the task's `dir` in board.json (for example `jobs/001-api-storage`, so the folder is `factory/jobs/001-api-storage/`).

## Loop
```
spec-writer (opus) -> GATE 1 (human) -> builder (opus) -> checks (gofmt, go vet, go test)
  -> commit -> code-reviewer (sonnet) + security-reviewer (opus) in parallel -> wait for both
  -> any CHANGES: back to builder, max 2 rounds -> GATE 2 (human) -> merge to main
```
- Failing checks go back to the builder before any review (this does not count as a review round).
- At most 2 review rounds in a row. If the second round does not end with PASS from both reviewers, set the task to `needs-human` and stop.

## Commands

### `/factory next`
1. Refuse if any task is `in progress` or `needs-human`. Tell the user which one.
2. Pick the first `todo` task whose dependencies are all `done` (see backlog.md). If none: say so.
3. Require a clean `git status` on `main`. Create branch `factory/<id>` and check it out. Create the job folder.
4. Set status `in progress`, stage `spec` in backlog.md and board.json. Spawn **spec-writer** with: task id, job folder. Wait.
5. Set stage `gate1`, `waiting: true`. Commit factory files on the branch. Show the user the spec in a short summary (in the user's language, simple) and **stop**.

### `/factory ok <task-id>`
Approves the gate the task is waiting at. Check `waiting: true` and that the id matches; otherwise refuse. A task in `needs-human` cannot be approved, only reworked.

**At gate1:**
1. Append to `decision.md`: date, "Gate 1: spec approved" (plus any user note, never quote the chat). Set `waiting: false`, stage `build`. Commit.
2. Spawn **builder** with: task id, branch, job folder. Wait. Remember the builder's agent id for resuming.
3. Run the checks and then the review round (below).

**At gate2:**
1. Append to `decision.md`: date, "Gate 2: approved", what the user tested. Ask the user what they tested if not known. Never quote the chat.
2. Set status `done`, stage `done`, `waiting: false` in backlog.md and board.json. Commit on the branch.
3. Check that `git status` is clean. If not, stop and tell the user what is uncommitted. Do not merge.
4. Merge into `main` with `git merge --no-ff factory/<id>`. Do not push unless asked.

### `/factory rework <task-id> <note>`
Allowed at gate1, at gate2 and for `needs-human`. Record the rework in `decision.md` (what was changed and why, one line, no chat quotes). Never delete or overwrite older reviews or notes.
- **At gate1:** write the note to `rework-note.md` in the job folder, spawn **spec-writer** again, return to gate1.
- **At gate2 or `needs-human`:** let F = the number of `round-*` folders in the job folder. Write the note to `rework-after-round-F.md` in the job folder. Set status `in progress`, stage `build`, `waiting: false`. Resume the builder (or start a new one and point it to the job folder), run the checks, then a review round. This starts a fresh count of review rounds: the limit of 2 applies to the rounds after this note.

## Review round
Round numbers only go up and are never reused. Let N = (number of `round-*` folders in the job folder) + 1.
Rounds in the current series = N minus the highest F of any `rework-after-round-F.md` (0 if there is none).

1. After the checks are green, commit all code, tests and `build.md` on the task branch (`factory(<id>): build, review round N`). Reviewers see only committed work through `git diff main...HEAD`, so never start a review with uncommitted changes.
2. Set stage `review`, round N. Create `round-N/` in the job folder.
3. In **one message**, spawn **code-reviewer** (sonnet) and **security-reviewer** (opus) in parallel, each with task id, job folder and N. Wait for both.
4. Read the first line of each review. Append the verdicts to `reviews` in board.json (`{ "round": N, "code": "PASS|CHANGES", "security": "PASS|CHANGES" }`); never remove older entries. Commit.
5. Both PASS: stage `gate2`, `waiting: true`. Stop. Then explain to the user (see "Gate 2 briefing").
6. Any CHANGES and fewer than 2 rounds in the series: send both review files to the builder (resume), rerun the checks, run the next round.
7. Any CHANGES and 2 rounds in the series: status `needs-human`, `waiting: true`, record in `decision.md`. Stop and report which findings remain.

## Checks
Run from the repo root, in this order, and show only failures:
```
gofmt -l .        # must print nothing
go vet ./...
go test ./...
```
Set stage `checks` while they run. If a check fails, send the output back to the builder (resume with SendMessage; if that is not possible, start a new builder and point it to the job folder) and run the checks again. After 3 failed attempts set status `needs-human`, `waiting: true`, record it in `decision.md` and stop.
Tests need no keys and no internet. Never start the program with real keys. Never read `.env`.

## Gate 2 briefing (chat only, simple and short)
- What was built, in a few bullets, explaining the Go code.
- Verdicts of both reviewers and open nits.
- **Exactly** how to test by hand (copy-paste commands). The user adds keys to `.env` themselves; never ask for keys in chat.
- Say clearly what was not tested for real.
- Then wait for `/factory ok <id>` or `/factory rework <id> <note>`.

## State rules
- After **every** step update `board.json` (status, stage, round, waiting, reviews, `updated`) and keep `backlog.md` status lines in sync. Commit factory files on the task branch with a clear English message (`factory(001): spec ready for gate 1`).
- `board.json` statuses: `todo`, `in progress`, `done`, `needs-human`. Stages: `spec`, `gate1`, `build`, `checks`, `review`, `gate2`, `done`.
- A task in `needs-human` always has `waiting: true`.
- `decision.md` per job: short, factual, professional. Per entry: date, gate, decision, what was tested. Never quote the chat. Nothing personal.
- "Later" ideas are never started. Only the user moves them up.
- Agents write only their own file: spec-writer `spec.md`, builder code + `build.md`, reviewers their `review-*.md`. Agents never commit; the orchestrator does.
