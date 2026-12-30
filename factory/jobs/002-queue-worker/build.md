# Build 002: Queue and worker (round 1)

## 1. What was built
- `internal/queue`: buffered channel of 100 IDs; `Enqueue` never blocks.
- `internal/worker`: the interfaces `AI` and `CRM`, the processing steps, the retry of temporary AI errors, and `Recover` with the restart rules.
- `internal/memo`: the new statuses, `reason`, `Update`, `AudioPath` and the read-write lock.
- `internal/api`: `POST /memos` enqueues after `Create` succeeds.
- `cmd/server`: `start` applies the restart rules, starts 3 workers and returns the HTTP handler. The placeholders are in `placeholder.go`.
- Tests for criteria 1 to 13. No new dependency.

## 2. Decisions and trade-offs
- **A CRM error gives `manual-check`** (gate 1 decision), with a reason and the report kept.
- **The port is taken before the restart rules run** (small addition to the spec). Otherwise a second program started by accident would requeue the memos of the first one and could write them to the CRM twice. Requests are still served only after the restart rules. This does not protect against a second program with another port and the same `DATA_DIR`.
- **Invalid JSON from the AI gives `failed`** (not in the spec). It cannot be saved, so the memo would otherwise stay `processing` and call the AI again after every restart.
- **The report keeps its text but not its formatting.** The store now writes `&`, `<` and `>` unescaped; whitespace between JSON tokens is still removed.
- **Order is not guaranteed above 100 waiting memos**, because the waiting goroutines compete for space. This also applies after a restart.
- **If a final status cannot be saved**, the memo stays as it is until the next restart. After a successful CRM write this means `submitting`, and then `manual-check`.
- **If the data directory cannot be read while looking for the audio**, the worker logs it and leaves the memo `processing`. Only an audio file that is really missing gives `failed`.
- The retry waits are not shortened in tests: `testing/synctest` runs them on a fake clock and checks the 1 s and 2 s.

## 3. How to test it by hand
From the repository root, in a POSIX shell (in Windows PowerShell use `curl.exe`):

```
go vet ./... && go test ./...
go run ./cmd/server
```

In a second terminal, with any audio file:

```
curl -F "audio=@recording.m4a" http://127.0.0.1:8080/memos
curl http://127.0.0.1:8080/memos/<id>
```

Expect `done` and a report with `"placeholder":true`.

Restart rule: stop the server, change `"done"` to `"submitting"` in `data/<id>.json`, start it again. The memo is now `manual-check` with a reason.

## 4. Not tested for real
- No real AI or CRM: both were only fakes or placeholders.
- Criterion 15 is left for the manual check. I ran the built program on Windows with random bytes named `.mp3`: the memo became `done` with the placeholder report. The restart rule above worked with the edited file, and a second program on the same port stopped with an error.
- A crash in the middle of an AI or CRM call was only simulated through files with the matching status.
- A full disk was only simulated by a fake store. Linux and macOS were not tested.

Checks on Windows: `gofmt -l .` prints nothing; `go vet ./...`, `go test ./...` and `go test -race ./...` pass.
