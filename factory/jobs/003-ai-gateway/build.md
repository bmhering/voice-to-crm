# Build 003: AI gateway (round 1)

## 1. What was built
- `internal/aigateway`: `gateway.go` (transcription, HTTP call, error texts) and `report.go` (instructions, strict schema, answer check).
- `internal/worker`: a panic in an adapter gives `failed` (AI) or `manual-check` (CRM); both interface comments also forbid file paths.
- `cmd/server`: `env.go` reads `.env`; the program stops without `OPENAI_API_KEY`; the gateway replaces `placeholderAI`. The fixed company list in `placeholder.go` has four invented names and `Test GmbH`, which the product owner asked for during the build for the manual test.
- Tests for criteria 1 to 11. No new dependency.

## 2. Decisions and trade-offs
- **The company list is loaded and the audio read before the first call**, so these errors cost nothing. The cause of a company list error is dropped, not logged.
- **Redirects are not followed.** They count as an unexpected status (permanent), so the recording is not sent elsewhere.
- **An interrupted answer is a connection error** (temporary), not a broken answer.
- **`finish_reason` must be `stop`**; every other value counts as incomplete. If the real API used another value, every report would fail.
- **Unknown extra fields in the model's answer are dropped**, not treated as an error.
- **The instructions use the role `developer`**, the transcript is the `user` message.
- **The audio is held in memory** during the transcription: at most about 25 MB per worker, plus buffer growth.
- **`.env`:** a `#` starts a comment only at the beginning of a line; behind a value it is part of the value. If a name occurs twice, the first line wins. A variable that is set but empty also counts as set, so an empty `OPENAI_API_KEY` in the environment hides the one in `.env`.
- **Spaces and line breaks around the key are removed.**

## 3. How to test it by hand
```
gofmt -l . && go vet ./... && go test ./...
```

Criterion 12 (product owner, real key, costs money): put `OPENAI_API_KEY=...` into `.env` in the repository root, then

```
go run ./cmd/server
```

In a second terminal (in Windows PowerShell use `curl.exe`):

```
curl -F "audio=@recording.m4a" http://127.0.0.1:8080/memos
curl http://127.0.0.1:8080/memos/<id>
```

Listed companies: Test GmbH, Brightwater Bakery Ltd, Falkenried Maschinenbau GmbH, Quillstone Logistics, Tannhof Medizintechnik AG. Send one recording that names one of them and a task "by Friday", and one with a company that is not listed.

If the transcription fails with HTTP 400, check the `keywords[]` encoding in `transcriptionForm` first.

## 4. Not tested for real
- **No call to OpenAI was made.** Requests and answers were only checked against a local fake, which was written from the spec. The points under "Not confirmed" in the spec are still open, and so is the role `developer`.
- The quality of the reports: choice of customer, dates, language, `unclear`.
- The real timeouts of 5 and 2 minutes; tests use 50 ms.
- The loader with a file that is really named `.env`, and the program stopping because of a malformed one. The loader tests use a temporary file with another name.
- Criterion 12.

Checks on Windows: `gofmt -l .` prints nothing; `go vet ./...`, `go test ./...` and `go test -race -count=3 ./...` pass. The built program was started in an empty temporary directory: without a key it stopped with the expected message, with a made-up key from the environment it started. No recording was sent.
