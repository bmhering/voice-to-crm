VERDICT: PASS

# Security review 004, round 1

No high or medium findings. No path was found on which our code sends a HubSpot write twice, and every failed write ends in `manual-check`. The four low findings do not block the task; L1 is the most useful one to fix.

Method: read the branch diff and the code it touches, and Go's HTTP client source (1.27.5, the installed version) for hidden repeats. On Windows, `gofmt -l .` prints nothing; `go vet ./...`, also with `GOOS=linux`, and `go test -race ./...` pass (one package from the Go cache). The findings come from reading the code; none was reproduced. Not done: any call to HubSpot or OpenAI, a start of the program, a power-loss or full-disk test, a dependency vulnerability scan. `.env` was not read.

## Findings

### L1 (low): if the final status cannot be saved, the details of a partial write are lost
`internal/worker/worker.go:122-129`, `internal/worker/worker.go:165-172`

`Submit` returns the exact list of what is written, unknown and not sent. `finish` logs it only after `Update` succeeded. If `Update` fails, for example on a full disk, `Run` logs only the disk error. The memo stays `submitting` until the restart, which gives the general "check the note and every task" text. Nothing is written twice, but the user no longer knows which parts are in HubSpot, although the program knew it.

Fix: in `finish`, include status and reason in the returned error, for example `fmt.Errorf("could not save status %q, reason %q: %w", status, reason, err)`. The reason holds no report content, so it may be logged.

### L2 (low): Go's HTTP client can still repeat a POST by itself
`internal/integration/hubspot.go:190-192`

Because the body is a `bytes.Reader`, `http.NewRequest` sets `GetBody`, which lets Go repeat the request on its own. In Go 1.27.5 this happens only if nothing was written, or if the HTTP/2 server says that it did not process the request (refused stream, or GOAWAY for a later stream). `build.md` states this correctly, so the risk is a server or proxy that reports it wrongly. `go.mod` allows Go 1.25; from memory, older versions also repeat after an HTTP/2 protocol error from the server, which is a weaker guarantee. That was not checked.

Fix (optional): set `req.GetBody = nil` for writes. The price is a few more `manual-check` memos when a connection is closed at the wrong moment. Otherwise keep the behaviour and build with a current Go version.

### L3 (low, still open from 003 L3): a key with a control character inside looks like a connection error
`cmd/server/main.go:50-56`, `internal/integration/hubspot.go:213-216`

`requiredKey` trims only the ends. Go refuses to send a header with a line break or control character inside, and `call` reports that as a temporary connection error. With such a HubSpot key, every memo fails after three attempts with a misleading reason. Nothing is sent and the key is not shown.

Fix: in `requiredKey`, reject a key that contains spaces or control characters, naming the variable and not the value.

### L4 (low): the creation of the data directory itself is not synced
`internal/memo/store.go:38`

`replaceFile` syncs the data directory, but on Linux the entry of a newly created data directory in its parent is not synced. A power loss soon after the very first start could remove the whole directory, including memos whose ID was already returned. It cannot cause a second CRM write, because the memo is gone too.

Fix: on non-Windows systems, sync the parent directory after `MkdirAll` created the directory, or accept the gap and state it in the README (006).

## Checklist

- **Keys and logs:** OK. The diff contains only fake keys, and `.env` is ignored and has no commit in the git history. The service key is used only in the `Authorization` header, over HTTPS to a fixed host, and redirects are not followed. Original errors and HubSpot bodies are dropped; a test puts key and report into the error body and checks error and log.
- **Error messages:** OK. Reasons contain only fixed texts, the HTTP status and the write numbers. The unreadable report case does not quote the report.
- **Duplicate HubSpot writes:** OK.
  - Writes are outside the retry loop, are sent one after the other and stop at the first error. A failed write is formatted with `%v`, so it never looks like `ErrTemporary`.
  - A failed company list inside `Submit` does wrap `ErrTemporary`, but the worker never repeats `Submit`.
  - `submitting` is saved before the first write. If saving fails, the CRM is not called.
  - Findings 002 L1 (rename on disk), L2 (status check) and L3 (directory lock) are fixed. The lock is taken before `Recover` and held until exit. It protects one data directory; two directories with the same HubSpot account hold different memos.
  - The Linux and macOS code for lock and directory sync was only vetted, never executed, as `build.md` says.
- **Partial writes:** OK. 4xx except 408 counts as rejected, everything else as unknown. After a crash the memo asks to check the note and every task, as accepted at gate 1. See L1 for the one case where details are lost.
- **Lost memos:** OK apart from L4. Audio and memo are on disk before the ID is returned; a failed sync removes both files and gives an error instead of an ID. The recording and the report are kept after every CRM error.
- **Untrusted model output:** OK. Customer, dates and limits (003 L2) are checked before the report is stored. `Submit` loads the company list again and needs exactly one match by name; the company ID comes only from HubSpot. Requests are built with `json.Marshal` and `url.Values`, so report text cannot change them.
- **HTML:** OK. Note and task bodies are escaped, company names included. Task subjects are plain text without escaping; that HubSpot shows them as text is an assumption. Suggestion for criterion 14: use one task title with `<b>` in it.
- **Link:** OK. Only `https` on `hubspot.com` or a subdomain, without user information; look-alike hosts are tested. For 005: the link must still be escaped as an attribute, and report and reason inserted as text.
- **Uploads:** not changed by this task. The type is still checked by extension only, as accepted in 001.
- **Unbounded memory:** OK. Answers are cut at 1 MB while reading, the list stops above 500 companies, an empty page that announces another one is an error, and a report has at most 20 tasks.
- **Timeouts on outgoing calls:** OK. 30 s per call including the answer.
- **Goroutines and channels:** OK. The package starts none, and response bodies are closed on every path.
- **Data leaving the machine:** new in this task, all company names of the HubSpot account go to OpenAI with each memo. This is needed to choose the customer; the README (006) should say so.
