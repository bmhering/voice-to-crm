# Spec 001: API and storage

## Goal
Accept a recording and never lose it: the client gets an ID only after the memo is safely on disk.

## Scope
- `POST /memos`: multipart upload, form field `audio`. Returns `202` with `{"id": "..."}`.
- `GET /memos/{id}`: returns one memo with status and report.
- `GET /memos`: returns a JSON array of all memos, newest first (`[]` if there are none).
- Rejection of wrong file types, empty files and files above OpenAI's upload limit.
- A program that starts the server.

## Out of scope
Queue, worker, status changes and resuming after restart (002); OpenAI calls and report structure (003); HubSpot (004); web page (005); README, key checks and GitHub Action (006); login, delete and paging.

## Design notes
**Packages** (module `voice-to-crm`)
- `cmd/server`: starts Gin. The environment variables `HOST`, `PORT` and `DATA_DIR` set the address and data directory; defaults are `127.0.0.1`, `8080` and `data` (already in `.gitignore`). Needs no keys.
- `internal/memo`: `Memo` type and file store. Separate from `api` because the worker needs it in 002.
- `internal/api`: routes and validation. Uses the store through a small interface: `Create(ext string, audio io.Reader) (Memo, error)`, `Get(id string) (Memo, error)`, `List() ([]Memo, error)`.

**Memo JSON**: `id`, `status`, `createdAt` (UTC), `report`. The only status in this task is `open`. `report` is raw JSON and `null` until 003 defines it.

**Storage**: two files per memo, `<id>.<ext>` (audio) and `<id>.json` (memo).
- Write audio first, then the JSON. Each goes to a temporary file, is synced, closed and renamed. A memo exists only once its JSON exists.
- On error, `Create` removes its files and returns the error; no ID is sent.
- IDs are random (`crypto/rand`, 32 hex characters). `Get` checks this format before touching the disk. The client's file name is used only for its extension, never as a path.
- `List` sorts by `createdAt`, newest first; memos with the same `createdAt` are sorted by `id` (ascending), so the order is always the same.
- `List` logs and skips an unreadable memo file, so one bad file does not hide the others.

**Validation**
- Types, by extension, ignoring case: `flac`, `mp3`, `mp4`, `mpeg`, `mpga`, `m4a`, `ogg`, `wav`, `webm`.
- Known limit: only the extension is checked. A renamed non-audio file is accepted here and fails later at OpenAI.
- Size: at most 25,000,000 bytes, one named constant. The request body is also capped (limit plus 1 MiB for multipart overhead), so an oversized upload is not read to the end.
- The 25 MB limit and the type list are checked against OpenAI's speech-to-text documentation (confirmed by the product owner). No live API test has been made.

**Errors**: always `{"error": "<clear message>"}`. Internal details are logged, not returned.

| Case | Code |
|---|---|
| Missing `audio` field, invalid multipart, empty file | 400 |
| Unknown or malformed ID | 404 |
| File too large (message names the limit) | 413 |
| Wrong file type (message lists allowed types) | 415 |
| Storage failure | 500 |

## Acceptance criteria
All automated tests use `httptest` and a temporary directory, without keys or internet.
1. A valid upload returns 202 and an ID; at that point the stored audio is byte-identical to the upload and the memo JSON exists.
2. Every allowed extension is accepted, also in upper case.
3. `GET /memos/{id}` returns the memo with status `open` and `report: null`; a report present in the stored JSON is returned unchanged.
4. `GET /memos` returns memos newest first, those with the same `createdAt` sorted by `id`, and `[]` when empty.
5. A new store on the same directory returns the memos saved before (restart).
6. A wrong type gives 415, an empty file 400, a missing field 400, each with an `error` message; nothing is left in the data directory.
7. A file of exactly the limit is accepted; one byte more gives 413, as does a body above the request cap; nothing is left in the data directory.
8. Unknown and malformed IDs, including path traversal attempts, give 404.
9. If the store fails, the response is 500 without an ID or internal details. If the audio stream breaks midway, `Create` returns an error and leaves no files.
10. With one corrupt memo JSON in the directory, `GET /memos` still returns the others.
11. `gofmt -l .` prints nothing; `go vet ./...` and `go test ./...` pass.
12. `[manual]` Start with `go run ./cmd/server`, upload a real recording, restart, and find it again through both GET routes.
13. With `HOST`, `PORT` and `DATA_DIR` unset, the configuration is `127.0.0.1`, `8080` and `data`.

## Open questions
None.
