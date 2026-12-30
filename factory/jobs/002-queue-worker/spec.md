# Spec 002: Queue and worker

## Goal
Process stored memos in the background: the AI makes a report, the CRM receives it. No memo is lost, and none is written to the CRM twice.

## Scope
- A queue of memo IDs, and several workers in parallel.
- One interface for the AI and one for the CRM, with placeholders behind them.
- Retry of temporary AI errors, then `failed` with a reason.
- Continuing after a restart.

## Out of scope
OpenAI calls, report structure and AI timeouts (003); HubSpot, CRM timeouts and partial writes (004); web page (005); graceful shutdown (a hard stop is covered by the restart rules); restarting failed memos by hand; new settings.

## Design notes
**Status** (`internal/memo`)

| Status | Meaning | After a restart |
|---|---|---|
| `open` | stored, waiting | queued |
| `processing` | AI is working | queued, AI starts again |
| `submitting` | report saved, CRM write may have started | set to `manual-check`, CRM not called |
| `done`, `failed`, `manual-check` | final | unchanged |

`Memo` gets a `reason` field (string, left out of the JSON when empty), set for `failed` and `manual-check`. Memo files from 001 stay readable.

**Store**: two new methods.
- `Update(m Memo) error` replaces the memo JSON with the existing `writeFile`. A read-write lock covers memo reads and replacements, because on Windows a rename can fail while a `GET` has the file open.
- `AudioPath(id string) (string, error)` finds the audio file by ID.

**`internal/queue`**: a buffered Go channel (100 IDs). `Enqueue(id)` never blocks: if the buffer is full, a goroutine holding only the ID waits for space. `api.New` takes the queue as a small interface; `POST /memos` enqueues after `Create` succeeds and still answers at once.

**`internal/worker`**: owns both interfaces and knows no provider.
```go
type AI interface { CreateReport(ctx context.Context, audioPath string) (json.RawMessage, error) }
type CRM interface { Submit(ctx context.Context, report json.RawMessage) error }
```
- Steps: save `processing`, call the AI, save the report together with `submitting`, call the CRM, save `done`.
- An AI error wrapping `worker.ErrTemporary` is retried: 3 attempts in total, waiting 1 s, then 2 s (shorter in tests). Any other AI error, or a missing audio file, gives `failed` at once.
- The CRM is called at most once per memo. If it returns an error, see the open question.
- If saving a status fails, the worker logs it and stops work on this memo. So the CRM is never called unless `submitting` is on disk, and the restart rules apply later.
- If the context is cancelled, the worker stops and leaves the memo's status as it is on disk.
- `reason` is visible to clients. It is a short sentence plus the error text of the AI or CRM; their errors must therefore never contain keys or payloads. File system details are only logged.

**`cmd/server`**: applies the restart rules (oldest memo first), starts 3 workers, then the HTTP server, so no memo is queued twice. If the memos cannot be listed, the program stops with an error. The placeholders live here: the AI returns a report clearly marked as a placeholder, the CRM sends nothing, and a log line at start says so.

## Acceptance criteria
Automated tests use fakes and a temporary directory, without keys or internet.
1. A memo sent by `POST /memos` reaches `done`; `GET /memos/{id}` shows the AI's report unchanged, and the CRM received the same report exactly once.
2. With 3 workers, 3 memos are in the AI at the same time; each of many queued memos is processed exactly once.
3. With all workers busy and the buffer full, `Enqueue` returns at once, and all memos are processed later.
4. If `Create` fails, nothing is queued.
5. Two temporary AI errors, then success: `done` after 3 AI calls. Three temporary errors: `failed` with a reason after 3 calls, CRM not called.
6. A permanent AI error gives `failed` with a reason after 1 call; a missing audio file gives `failed` without an AI call. The CRM is not called, and the worker goes on with the next memo.
7. When the CRM is called, `submitting` and the report are already on disk. If saving them fails, the CRM is not called.
8. After a restart, `open` and `processing` memos reach `done`.
9. After a restart, a `submitting` memo becomes `manual-check` with a reason, keeps its report, and neither AI nor CRM is called. Final memos are unchanged.
10. If the context is cancelled during the AI call or a retry wait, the worker stops promptly and the memo stays `processing`.
11. A CRM error leads to exactly one CRM call and the status decided in the open question, with a reason and the report kept.
12. Parallel `Update`, `Get` and `List` calls on the same memo give no errors, and no memo is missing from the list.
13. A memo file from 001 (without `reason`) loads.
14. `gofmt -l .` prints nothing; `go vet ./...` and `go test ./...` pass.
15. `[manual]` Start with `go run ./cmd/server`, upload a file, and see it become `done` with the placeholder report.

## Open questions
1. The backlog does not say what happens if the CRM returns an error while the program keeps running. Proposal: `manual-check`, because the write may have arrived. Task 004 can narrow this once HubSpot's errors are known.
