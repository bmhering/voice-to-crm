VERDICT: CHANGES

# Code review 006, round 1

Checks on Windows: `gofmt -l .` prints nothing; `go vet ./...` (also with `GOOS=linux`) and `go test -count=1 ./...` pass with both keys unset.

Acceptance criteria: 1 to 3 and 5 are fulfilled. 4 is not fulfilled because of finding 1. Criteria 6 to 9 are for the product owner and were not tested here. The workflow was checked by reading only, it has not run.

## Findings

### 1. must: README promises a retry that does not happen
`README.md:76`

"Temporary errors before the first write, for example from OpenAI, are tried up to three times." This is not true for all of them. `HubSpot.Submit` loads the company list again before the first write (`internal/integration/submit.go:82`). A temporary error there (HTTP 429 or 5xx, timeout, failed connection) is not retried: `internal/worker/worker.go:123-133` sets the memo to `manual-check` at once. Only errors from `AI.CreateReport` are retried (`internal/worker/worker.go:144-163`), which includes the first load of the company list.

Fix (README only, no code change), for example: "Temporary errors while the report is created (from OpenAI, or while loading the company list for it) are tried up to three times. After the report is saved, nothing is tried again."

### 2. nit: "Unfinished memos continue after a restart" is too broad
`README.md:73`

A memo interrupted in `submitting` is unfinished but does not continue; it becomes `manual-check` (`internal/worker/recover.go:26-31`). The bullet at line 76 implies this, but the sentence can be exact.

Fix: "Memos that are `open` or `processing` continue after a restart."

### 3. nit: wording rule "no mention of a person"
`README.md:105`

"with a person approving every spec and every result" states only what the process does and names nobody, so it seems within the intent of the rule. Read literally, the spec excludes it.

Fix, if the rule is meant literally: "with a manual approval of every spec and every result".

## Checked without findings
- README: all eight sections; start command, Go version, `.env` handling, defaults, `curl` routes, file types, the six statuses, limits (500 companies, 25 MB, one program per `DATA_DIR`) and the data sent to OpenAI match the code.
- Workflow: triggers, `permissions: contents: read`, Go version from `go.mod`, the three steps, only `checkout` and `setup-go`, no secrets. The `gofmt` step also fails if `gofmt` itself fails, because the default shell runs with `-e`.
- `app.js`: the warning condition matches the spec; the upload limit of 6 minutes is longer than `ReadTimeout` of 5 minutes (`cmd/server/main.go:92`); an abort keeps the recording and nothing is sent again.
- `.env.example` and the two new tests match criteria 1 and 2 and need no keys or internet.
- No overengineering.
