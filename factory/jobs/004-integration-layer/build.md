# Build 004: Integration layer (round 1)

## 1. What was built
- `internal/integration`: `hubspot.go` (HTTP call, error classes, company list, link check) and `submit.go` (note, tasks, assignment task, error text). It replaces both placeholders; `placeholder.go` is removed.
- `internal/memo`: `CRMLink`; `replaceFile` waits until the rename is on disk (L1); `LockDir` (L3). The operating system parts are in `disk_unix.go` and `disk_windows.go`.
- `internal/worker`: `Submit` returns a link; only `open` and `processing` memos are processed (L2); new reasons.
- `internal/aigateway`: report limits, exported `Unclear`, and the cause of a company list error is kept.
- `cmd/server`: needs `HUBSPOT_SERVICE_KEY` and takes the lock before `Recover`.
- `golang.org/x/sys` is now a direct dependency, same version.
- Automated tests for criteria 1 to 12.

## 2. Decisions and trade-offs
- **Error text**, for example: `written: note, task 1 of 3; unknown, may exist: task 2 of 3 (HubSpot did not answer in time); not sent: task 3 of 3`.
- **A failed write never wraps `worker.ErrTemporary`**, also not for 429 or 500, so no caller can take it as repeatable.
- **"Sent once" is about our code.** Go's HTTP client may resend a POST by itself only if it knows that the server did not process it, for example when an idle connection turns out to be closed before anything was written.
- **The limit of 500 counts all companies**, also those without a name or with a duplicate name.
- **A company named "Unclear" in any spelling is skipped**, not only the lower-case form.
- **A list answer without `results`, with a company without ID, or with an empty page that announces another one** counts as broken. The last rule prevents an endless loop.
- **Task bodies:** a task with a due date has no body; without one the body says "No due date was mentioned." Subjects are sent as plain text, not escaped.
- **More than 20 follow-ups:** the instructions also ask the model to combine related ones and leave none out.
- **`Store.write`** is a field so that a test can report an error after the rename. If the directory sync fails for `submitting`, the CRM is not called; the file may already say `submitting`, so the memo becomes `manual-check` after a restart.
- **`.lock` stays in the data directory** after the program ends. Only the operating system lock counts, not the file.

## 3. How to test it by hand
```
gofmt -l . && go vet ./... && go test ./...
GOOS=linux go vet ./... && GOOS=windows go vet ./...
```
The second line is for Git Bash, Linux and macOS.

Criterion 14 (product owner, real keys, costs money and writes to HubSpot): put `OPENAI_API_KEY=...` and `HUBSPOT_SERVICE_KEY=...` into `.env` in the repository root, then

```
go run ./cmd/server
```

In a second terminal (in Windows PowerShell use `curl.exe`):

```
curl -F "audio=@recording.m4a" http://127.0.0.1:8080/memos
curl http://127.0.0.1:8080/memos/<id>
```

Send one recording about "Test GmbH" with a dated task and one about a customer that is not in HubSpot. Check the note, the tasks, the date, how the bodies look, and `crmLink`.

Criterion 15: while the program runs, start a second one with the same `DATA_DIR`. It must stop with "data directory ... is in use by another running program".

```
PORT=8081 go run ./cmd/server                    # Git Bash, Linux, macOS
$env:PORT='8081'; go run ./cmd/server            # Windows PowerShell
```

## 4. Not tested for real
- **No call to HubSpot or OpenAI was made.** Requests and answers were only checked against a local fake written from the spec. All points under "Not confirmed" in the spec are still open.
- **`hs_timestamp` is sent as text, such as `2027-03-05T10:00:00Z`.** The spec does not state the accepted format, so check the date in criterion 14 first.
- **OpenAI with a long company list:** the names are sent as allowed values and as keywords. Whether OpenAI accepts up to 500 of them was not checked.
- **Linux and macOS:** only `go vet` was run for them. The lock and the directory sync there have never been executed.
- **A real power loss** and a failing directory sync. The cleanup after such an error is tested with a simulated error.
- The real timeout of 30 s; tests use 50 and 500 ms.
- Whether the model keeps to the limits. A report above them fails.
- Criterion 14.

Checks on Windows: `gofmt -l .` prints nothing; `go vet ./...` (also with `GOOS=linux`, `darwin` and `windows`) and `go test -race ./...` pass. The built program was started in an empty temporary directory with made-up keys and without any upload: without `HUBSPOT_SERVICE_KEY` it stopped and named the variable; a second program with another `PORT` and the same `DATA_DIR` stopped with the lock message; after the first one was killed, a new one started. Criterion 15 is therefore checked on Windows with made-up keys.
