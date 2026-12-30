# Spec 004: Integration layer

## Goal
Write each report to HubSpot, on the right customer, and never write it twice.

## Scope
- `internal/integration`: company list, note and tasks, or one assignment task. It replaces both placeholders.
- Partial writes and the HubSpot link become visible in the memo.
- Review findings 002 L1 to L3 and 003 L2.

## Out of scope
Web page (005), README and one-command start (006), creating companies, contacts or task owners, approval before writing, automatic repair of a partial write.

## Design notes
**`internal/integration`** (`net/http` only)
```go
func New(serviceKey string) *HubSpot
func (h *HubSpot) Names(ctx context.Context) ([]string, error)                               // aigateway.Companies
func (h *HubSpot) Submit(ctx context.Context, report json.RawMessage) (link string, err error) // worker.CRM
```
- **Company list:** all pages are read. Names are trimmed; empty ones and `unclear` are skipped. Names that differ only in case count as the same and are listed once. More than 500 companies is an error, never a cut list.
- **Submit:** loads the list again and looks up the customer.
  - Exactly one match: first one note (contact, summary), then one task per report task, each created together with its association (190, 192).
  - `unclear`, no match or several matches: one task "Assign customer" without a company. Its body holds the whole report, including tasks and due dates, and says which case it is.
- **Writes:** one after the other, each sent once, stopping at the first error. HTTP 4xx except 408 means "rejected". Everything else (timeout, connection error, other status, answer without an ID) means "unknown, may exist".
- **Error text:** says what was written, what was rejected or is unknown, and what was not sent, by number ("task 2 of 3"), without report content, because reasons are logged. If the list cannot be loaded, it says that nothing was written.
- **Text:** note and task bodies are treated as HTML: report text and company names are escaped, line breaks become `<br>`. Subjects are one line.
- **Dates:** a due date is sent as 12:00 in the server's time zone.
- **Link:** the `url` field of the HubSpot object: of the matched company from the company list, or of the created assignment task. It must be `https` on `hubspot.com` or a subdomain. Without a usable `url`, the link stays empty and the memo is still written.
- **Calls:** 30 s timeout including the answer, at most 1 MB per answer, no redirects. Error texts are fixed, with at most the HTTP status; no keys or bodies in errors or logs.

**Changes to existing code**
- `worker.CRM`: `Submit` also returns the link, possibly together with an error. `memo.Memo` gets `CRMLink` (`crmLink`, omitted if empty), saved with `done` and `manual-check`. Every submit error stays `manual-check`, now with the reason "Check the CRM, the report may be missing or incomplete: ...".
- `worker.process` (L2): stops with an error unless the status is `open` or `processing`.
- `worker.Recover`: the reason for an interrupted memo asks to check the note and every task.
- `memo.writeFile` (L1): the rename must be on disk before it returns: directory sync on Linux and macOS, `MoveFileEx` with write-through on Windows. An error is returned, so the CRM is not called. `Create` still leaves no files behind on error.
- `memo.LockDir(dir)` (L3): exclusive operating system lock on `<dir>/.lock`, released when the process ends, also after a crash. `main` takes it before `Recover` and holds it until exit. If it is taken, the program stops with a clear message.
- `aigateway`: at most 20 tasks, 200 characters for title and contact, 5,000 for the summary. The instructions name these limits; an answer above them is a permanent error ("the report is too long"). The constant for `unclear` is exported. A company list error keeps its cause, and temporary ones (connection, timeout, 408, 429, 5xx) wrap `worker.ErrTemporary`: this is a read before any paid call, so repeating it is safe.
- `cmd/server`: reads `HUBSPOT_SERVICE_KEY`; if missing or empty, the program stops and names the variable. `placeholder.go` and its log line are removed.

**HubSpot details**
- **Tested**, from the brief: API v3, association types 190 and 192.
- **Documented** (read in HubSpot's documentation on 2026-12-28, no API call made):
  - `GET /crm/v3/objects/companies` with `properties=name`, `limit`, `after`; next page in `paging.next.after`. Each result has a `url` field.
  - `POST /crm/v3/objects/notes`: `hs_timestamp` (required), `hs_note_body` (at most 65,536 characters)
  - `POST /crm/v3/objects/tasks`: `hs_timestamp` (required, is the due date), `hs_task_subject`, `hs_task_body`, `hs_task_status` (`NOT_STARTED` or `COMPLETED`; we send `NOT_STARTED`)
  - `associations` array in the create request: `to.id`, `types[]` with `associationCategory` = `HUBSPOT_DEFINED` and `associationTypeId`
  - `Authorization: Bearer <token>`, documented for private app tokens. Rate limit: status 429.
- **Not confirmed** (criterion 14 is the first check):
  - the documentation of service keys, and the exact scopes for creating notes and tasks
  - whether note and task bodies are shown as HTML
  - whether the answer to creating a task contains `url`; if not, the assignment task has no link
  - the largest page size of the company list; we send `limit=100`

## Acceptance criteria
Automated tests use a local `httptest` server, fake keys and temporary directories.
1. `Names` reads several pages and applies the name rules above; 501 companies give an error.
2. Match: one note, then every task, in order, with the right company ID, types 190 and 192, due dates and key. The link is the `url` of the company.
3. `unclear`, a missing company and a duplicate name each give exactly one task without association, holding the full report, and no note. The link is the `url` from the answer to creating the task.
4. For 400, 408, 429, 500, timeout, dropped connection and an answer without an ID, on the note and on a middle task: no request is repeated, nothing more is sent, and the error states correctly what is written, rejected or unknown, and not sent.
5. If the list fails in `Submit`, nothing is written and the error says so. If the `url` of the company or the assignment task is missing, not `https` or on a foreign domain (also `evilhubspot.com`), everything is written without an error and the link is empty.
6. HTML in report text arrives escaped. A report at all limits, made only of characters that need escaping, gives a body below 65,536 characters.
7. If HubSpot's error body contains the key and the report, neither appears in the error or the log.
8. Worker: a link returned with success or with an error is stored and returned by `GET /memos/{id}`; an error gives `manual-check` with its reason.
9. `submitting`, `done`, `failed` and `manual-check` memos cause no AI or CRM call and stay unchanged when their ID is queued.
10. A second lock on the same directory fails; after release it succeeds. If saving `submitting` fails, the CRM is not called.
11. Reports at the limits pass, one above each limit is a permanent error. A temporary company list error is retried, a 401 is not.
12. A missing or empty `HUBSPOT_SERVICE_KEY` gives a start error that names the variable.
13. `gofmt -l .` prints nothing; `go vet ./...` and `go test ./...` pass without keys; `go vet ./...` also passes with `GOOS=linux` and `GOOS=windows`.
14. `[manual]` With the real keys and the test account: a recording about "Test GmbH" with a dated task gives one note and one task on that company, with the right date; an unknown customer gives one assignment task and no new company. The company link opens the right record; the assignment task link does too, or is empty if HubSpot sends no `url`.
15. `[manual]` A second program with another `PORT` and the same `DATA_DIR` stops with the lock message.

A real power loss is not tested; L1 is checked by code review.

## Decisions (accepted at gate 1)
1. **Task without a due date:** HubSpot requires a date, so the time of writing is sent and the task body states "No due date was mentioned". The assignment task also gets the time of writing.
2. **Crash during the write:** progress is not saved between writes, so the memo cannot say which parts arrived. It only asks to check the note and every task.
3. **Windows write-through:** `golang.org/x/sys` becomes a direct dependency (already in `go.mod` as an indirect one).
4. **Limits:** 20 tasks, 200 and 5,000 characters, 500 companies. A report above them fails and the recording is kept.
