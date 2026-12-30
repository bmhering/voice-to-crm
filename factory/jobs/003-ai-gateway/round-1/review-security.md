VERDICT: PASS

# Security review 003, round 1

No high or medium findings. L1 is the one to act on first: from this task on, an upload costs real money.

Method: read the branch diff and the code it touches. On Windows, `gofmt -l .` prints nothing, and `go vet ./...` and `go test -race ./...` pass (partly from the Go cache). A throwaway program outside the repository, with a fake key and a local server, confirmed the behaviour in L3 and that the logged stack does not contain the panic value. Not done: any call to OpenAI, a start of the program, a dependency vulnerability scan. `.env` was not read.

## Findings

### L1 (low, already planned as 007): other websites can now trigger paid OpenAI calls
`internal/api/api.go:65`, `cmd/server/main.go:67`

This is finding L1 of review 001, now with a cost. A `multipart/form-data` POST needs no CORS preflight, so a web page open in the user's browser may be able to upload files to `127.0.0.1:8080`, depending on the browser's local network protection. Each upload with an allowed extension causes at least one OpenAI call, up to three when errors are temporary. The number of memos is not limited. From 004 on, such uploads also write to HubSpot.

It stays low because the server listens on `127.0.0.1` by default, runs only for manual tests until delivery, and the backlog closes the gap in 007.

Fix: do the cross-origin part of 007 before the program runs with a real HubSpot key (004): wrap the handler with `http.NewCrossOriginProtection().Handler(...)`. Until then, stop the program after a manual test and set a spending limit on the OpenAI project.

### L2 (low now, relevant for 004): the size of a report is limited only by the 1 MB answer limit
`internal/aigateway/report.go:123-154`

The answer check does not limit the number of tasks or the length of `contact`, `summary` and task titles. A faulty model answer, or a recording that steers the model, can give a report with thousands of tasks. Today this only makes a memo file larger. In 004 each task becomes a HubSpot write, which cannot be undone automatically, and a text that is too long can fail after a part was written.

Fix: in `parseReport`, treat an answer above fixed limits as broken, for example 50 tasks, 200 characters for title and contact, and 10,000 for the summary; check the numbers against HubSpot's limits. At the latest, do it in 004 before the first write.

### L3 (low): a key with a line break or control character inside is reported as a connection error
`cmd/server/main.go:37`, `internal/aigateway/gateway.go:162-165`

Only the ends of the key are trimmed. Go refuses to send a header with a control character inside, and `post` reports this as a temporary connection error. Every memo is then tried three times and fails with a misleading reason. Nothing is sent and the key is not shown.

Fix: in `loadConfig`, reject a key that contains spaces or control characters, with a message that names the variable and not the value.

## Checklist

- **Keys and logs:** OK. The diff contains only obviously fake keys (`test-key-123`, `sk-secret`). `.env` is ignored and has no commit in the git history. The key is used only in the `Authorization` header, over HTTPS to a fixed host. Redirects are not followed. Loader errors give the line number only, and `config` is not logged.
- **Error messages:** OK. The gateway drops the original errors and response bodies and uses fixed texts with at most the HTTP status; tests check this for key, transcript and path. Clients can see that OpenAI rejected the key (401), as the spec wants. A panic gives a generic reason, and the log gets the stack without the panic value.
- **Uploads:** unchanged since 001; the type is still checked by extension only, as accepted there. OpenAI receives `audio.<ext>`, with an extension from the allowed list and never the client's file name.
- **Untrusted model output:** OK for this task, apart from L2. Required fields, customer, dates, finish reason and refusal are checked in code, without relying on the schema. Unknown fields are dropped, and the customer must be on the given list or `unclear`. The transcript is a separate user message and marked as data. This lowers the risk of prompt injection but does not remove it: a recording can still steer the free texts or the choice among listed companies.
- **For 004:** the check against the real company list does not apply yet. The real list must meet the contract of `Companies` (`gateway.go:34`): unique names, none empty, none called `unclear`. Two companies with the same name would otherwise be indistinguishable.
- **For 005:** report and reason must be inserted into the page as text, never as HTML.
- **Duplicate HubSpot writes:** HubSpot does not apply yet. The CRM call is still outside the retry loop, and a panic in it gives `manual-check` with the report kept, so it is not repeated. L1 to L3 of review 002 are still open and, as the spec says, due before 004.
- **Lost memos:** OK. Finding L4 of review 002 (panic stops the program) is fixed and tested. A cancelled context leaves the status on disk, so the memo continues after a restart.
- **Goroutines and channels:** OK. The gateway starts none of its own, and response bodies are closed on every path.
- **Unbounded memory:** OK. Answers are cut at 1 MB while reading. The audio is held in memory during the transcription: at most 25 MB per file, plus buffer growth, for three workers.
- **Timeouts on outgoing calls:** OK. 5 and 2 minutes, each including reading the answer, and both calls stop when the context is cancelled. If OpenAI does not answer, one memo can occupy a worker for about 15 to 21 minutes over three attempts; other memos wait but are not lost.
- **Data leaving the machine:** recordings, transcripts and company names go to OpenAI. This is the purpose of the task; the README (006) should say so.
