# Build 007: Security (round 1)

## 1. What was built
- `internal/api/guard.go`: one Gin middleware after logger and recovery. It checks the `Host` header, then the origin with `http.CrossOriginProtection`. Both answer 403 with a JSON `error`.
- `api.New` and `start` take the configured `HOST`; `main` passes `cfg.host`.
- Tests for criteria 1 to 8 in `guard_test.go` and `start_test.go`. Existing assertions are unchanged. No new dependency.

## 2. Decisions and trade-offs
- **Gin's trailing-slash redirect is off** (not in the spec). Gin sends it before any middleware, so `/memos/` with a foreign `Host` got a redirect instead of 403. Now `/memos/` gives the usual 404 instead of a redirect to `/memos`.
- **The trailing dot is only ignored for names**, as in the spec: `localhost.` is accepted, `127.0.0.1.` is not.
- **The cross-origin message always speaks of uploads**, also for a foreign `POST` to an unknown path.

## 3. How to test it by hand
```
gofmt -l . && go vet ./... && go test ./...
```

Criterion 10 (product owner): start the program with `go run ./cmd/server`. Save this as `form.html` outside the repository, open it from disk in a browser and submit a small file:

```html
<form action="http://127.0.0.1:8080/memos" method="post" enctype="multipart/form-data">
  <input type="file" name="audio"><button>Send</button>
</form>
```

Expected: 403 with "uploads from other web pages are not allowed". Use a `.txt` file to be sure that nothing can reach OpenAI: without the check it would get 415. Then (in Windows PowerShell use `curl.exe`):

```
curl http://localhost:8080/memos
curl -H "Host: evil.example" http://127.0.0.1:8080/memos
```

Expected: the list without a new memo, then 403.

## 4. Not tested for real
- **No browser was used.** The headers were set by hand in tests and with `curl`. Criterion 10 is open.
- No real DNS rebinding, only a foreign `Host` header.
- No start with `HOST` set to `0.0.0.0` or a name; only the handler was tested with these values.
- The server answers before it has read the upload and may close the connection. `curl` still showed the 403 for a 20 MB file (three tries on this machine); a browser could show a connection error instead for a large file. Nothing is stored either way.

Checks on Windows: `gofmt -l .` prints nothing; `go vet ./...`, `go test ./...` and `go test -race -count=3 ./...` pass. The built program was also started in an empty temporary directory with a made-up key: `GET` through `localhost` gave 200; uploads with `Origin: null` and requests with a foreign or empty `Host` gave 403; nothing was stored. Only `.txt` files were sent, so nothing could reach OpenAI.
