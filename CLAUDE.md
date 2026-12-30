# Project rules

Voice-to-CRM backend in Go, built task by task through the software factory (`/factory`).

- Product: `factory/brief.md`. Work: `factory/backlog.md`. State: `factory/board.json`.
- Language: all files, code, comments and commits in professional English.
- Go standard library first, Gin for HTTP. No database, Redis or cloud services. No overengineering.
- Checks before any review: `gofmt -l .` (must print nothing), `go vet ./...`, `go test ./...`.
- Tests need no API keys and no internet. Use fakes behind the two interfaces (AI, CRM).
- Secrets live only in `.env` (never committed). Never read `.env`. Never start the program with real keys. Never log keys or full API payloads.
- Agents get context from files, write only their own file, and never approve a gate or merge.
- Only the orchestrator (the `/factory` session) writes `board.json`, `backlog.md` and `decision.md`.
- Do not invent results. Anything not tested for real is stated as untested.
- Nothing personal in the repo.
- The Go module is named `voice-to-crm`, without a github.com prefix. Own imports read `voice-to-crm/internal/...`.
