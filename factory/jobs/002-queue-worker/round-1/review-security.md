VERDICT: PASS

# Security review 002, round 1

No high or medium findings. The low findings do not block this task, but L1 to L3 should be closed before a real CRM is connected (004), because duplicate writes then become possible for real.

Method: read the branch diff and the code. On Windows, `gofmt -l .` prints nothing, and `go vet ./...` and `go test -race ./...` pass (test results came from the Go cache). The findings come from reading the code; none was reproduced. Not done: a dependency vulnerability scan, a real power-loss or full-disk test, a run of the program.

## Findings

### L1 (low now, likely medium from 004): a power loss can undo `submitting` after the CRM was called
`internal/memo/store.go:201`, relied on in `internal/worker/worker.go:101-108`

The file is synced, but the rename is not: the directory is never synced. A crash of the program is safe. After a power loss or operating system crash, the old memo file with `processing` can come back although `Update` had returned and the CRM call had started. `Recover` then queues the memo and the CRM gets the report a second time. This is the gap of finding L2 in review 001, now with a worse effect.

Fix: after the rename, open the directory and call `Sync` on it on non-Windows systems, and return its error. State the remaining gap on Windows in the README (006).

### L2 (low): the worker does not check the status before it starts
`internal/worker/worker.go:74-81`

`process` sets any memo to `processing`, including one that is `submitting` or final. Today every ID is queued once, so this cannot happen. "Never written twice" therefore depends only on the callers of `Enqueue`; a later change that queues an ID twice would write to the CRM twice.

Fix: after `Get`, return an error unless the status is `open` or `processing`. Add a test that `submitting`, `done`, `failed` and `manual-check` memos cause no AI or CRM call and stay unchanged.

### L3 (low): two programs can share one data directory
`cmd/server/main.go:44-49`

Taking the port first stops the common accident, but not a second program with another `PORT`, as `build.md` says. A different `HOST` with the same port may also get past it, depending on the operating system. The second program would queue the first one's `open` and `processing` memos, and both could write them to the CRM.

Fix: hold an exclusive lock for the data directory while the program runs, or state clearly in the README (006) that one `DATA_DIR` belongs to one running program.

### L4 (low now, relevant from 003): a panic in an AI or CRM adapter stops the whole program, possibly after every start
`internal/worker/worker.go:64`

Workers run outside Gin's recovery. A panic, for example on an unexpected model answer, ends the program. The memo is still `processing`, so it is queued again at the next start and can cause the same panic and another paid AI call. The placeholders cannot panic.

Fix: recover inside `process`. A panic before `submitting` was saved gives `failed`, a later one gives `manual-check`, each with a generic reason. Log the memo ID, but do not log payloads.

### L5 (low): a passing disk error leaves a memo waiting until the next restart
`internal/worker/worker.go:64-66`, `internal/memo/store.go:143-147`

If a read or status write fails once, the worker logs it and drops the ID, as the spec says. `Recover` likewise only logs memo files that `List` cannot read. Nothing is lost on disk, but clients see `open`, `processing` or `submitting` without an end.

Fix: none required for this task. State in the README (006) that a restart continues such memos.

## Checklist

- **Keys and logs:** OK. The diff contains no keys, and `.env` is ignored and has no commit in the git history. The new log lines contain memo IDs, statuses, reasons and error texts, not reports. AI and CRM error texts go to clients and logs unfiltered. The interface comments forbid keys and payloads in them, but nothing enforces this, so 003 and 004 must build their own short error texts instead of passing on response bodies.
- **Uploads:** checks unchanged from 001 and still in place, including the known limit that the type is checked by extension only. A memo is queued only after `Create` succeeds.
- **Paths:** OK. `Update` and `AudioPath` accept only IDs of 32 hex characters, and the audio path comes from the directory listing.
- **Untrusted model output:** mostly does not apply yet (003). The report is checked only for valid JSON; schema, size limit and customer check are still to come. Reports are now returned without HTML escaping, which is safe as `application/json`; the web page (005) must insert report and reason as text, never as HTML.
- **Duplicate HubSpot writes:** OK for this task apart from L1 to L3; HubSpot itself does not apply yet (004). The CRM call is outside the retry loop, `submitting` is saved before it, and a CRM error or a restart during it gives `manual-check`. Detecting partial writes belongs to 004.
- **Lost memos:** OK apart from L1 and L5. Audio and JSON are written before the ID is returned, and unfinished memos are queued again at start. Every early stop is logged, except a cancelled context while the worker is idle.
- **Goroutines and channels:** OK. Above 100 waiting IDs each further ID holds one small goroutine, which ends when a worker takes it. They would remain after a cancelled context, but the program currently never cancels it.
- **Unbounded memory:** acceptable. The number of waiting goroutines and the size of `GET /memos` grow with the number of memos; there is no limit on either.
- **Timeouts on outgoing calls:** does not apply yet; there are no outgoing calls. The worker sets no deadline itself, so three hanging calls would stop all processing. 003 and 004 must set a timeout on every call.
- **Error messages:** OK. File system details are only logged, and API errors stay generic.
- **Still open from 001:** cross-origin uploads (planned as 007, but real OpenAI and HubSpot calls start in 003 and 004, so consider doing it earlier) and the missing `WriteTimeout`.
