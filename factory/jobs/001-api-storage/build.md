# Build 001: API and storage (round 1)

## 1. What was built
- `cmd/server`: starts Gin; `HOST`, `PORT`, `DATA_DIR` with the defaults from the spec. Needs no keys.
- `internal/memo`: `Memo` type and file store (`Create`, `Get`, `List`).
- `internal/api`: the three routes, validation and JSON errors, using the store through a small interface.
- `go.mod`, `go.sum`: the only direct dependency is Gin v1.12.0.
- Tests for the automated acceptance criteria (1 to 11 and 13).

## 2. Decisions and trade-offs
- **Upload is parsed completely before it is stored.** A cut-off or oversized request therefore never reaches the data directory. Above 1 MiB, Go keeps the upload in a file in the system temp directory during the request and the handler removes it. A hard crash in that moment can leave this file behind.
- **Hard crash during `Create`** can leave a `*.tmp` file or an audio file without JSON. The client never got an ID for it and `List` ignores it. There is no cleanup job.
- **The directory itself is not synced after the rename**, because the spec asks for file sync only. On Linux, a power loss right after the 202 could in theory lose the rename.
- **A memo file whose `id` does not match its name counts as unreadable** (for example `{}`): `List` skips it, `GET /memos/{id}` answers 500.
- **Empty environment variables count as unset**, so an empty `HOST` does not listen on all interfaces.
- Small additions beyond the spec: unknown routes and panics also answer with a JSON `error`, and the server has read timeouts (10 s for headers, 5 min for a request).
- `go.mod` says `go 1.25.0`, so that a slightly older Go also works. Only Go 1.27.5 was used here.

## 3. How to test it by hand
From the repository root, in a POSIX shell (in Windows PowerShell use `curl.exe`):

```
go vet ./... && go test ./...
go run ./cmd/server
```

In a second terminal, with a real recording:

```
curl -i -F "audio=@recording.m4a" http://127.0.0.1:8080/memos
curl -i http://127.0.0.1:8080/memos
curl -i http://127.0.0.1:8080/memos/<id>
```

Stop the server with Ctrl+C, start it again and repeat the two GET requests: the memo is still there. The files are in `data/`.

Error case, expect 415:

```
curl -i -F "audio=@README.md" http://127.0.0.1:8080/memos
```

## 4. Not tested for real
- Criterion 12 is open. I ran the built program on Windows with `curl` and a 300 KB file of random bytes named `.mp3`: 202, identical bytes on disk, found again through both GET routes after a restart, and 413 for a 40 MB file. No real recording was used.
- No file was sent to OpenAI, so the size limit and type list are not tested against the live API.
- The 500 answers were tested only with a fake store. A full disk and a power loss were not tested.
- Linux and macOS were not tested.

Checks on Windows: `gofmt -l .` prints nothing; `go vet ./...`, `go test ./...` and `go test -race ./...` pass.
