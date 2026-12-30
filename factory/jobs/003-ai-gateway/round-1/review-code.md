VERDICT: PASS

# Code review 003: AI gateway (round 1)

## Summary
- Acceptance criteria 1 to 11 are fulfilled and covered by tests that use a local `httptest` server, fake keys and temporary files.
- Criterion 12 (manual, real key) is untested. No call to OpenAI was made, so the `keywords[]` encoding, the strict schema request and `finish_reason`/`refusal` are only checked against the local fake.
- Checks run on Windows: `gofmt -l .` prints nothing; `go vet ./...`, `go test -count=1 ./...` and `go test -race -count=1 ./...` pass.
- No data race found, no new dependency, nothing beyond the spec worth removing. `Test GmbH` in the company list was requested by the product owner.

## Findings (no `must`)

### 1. nit: an empty environment variable hides the value in `.env`
`cmd/server/env.go:38`

`os.LookupEnv` treats `OPENAI_API_KEY=""` in the environment as set. The program then stops with "set it in .env or in the environment" although `.env` has the key, which is confusing. `loadConfig` also says that empty variables count as unset. The code follows "variables already set win" and `build.md` records the choice.

Fix (optional): use `if os.Getenv(name) != "" { continue }`, adjust the comment and add a test case. If the current behaviour stays, no change is needed.

### 2. nit: the failure reason reads "report: ..." twice over
`internal/aigateway/gateway.go:85`

The stored reason becomes, for example, "The AI could not create a report: report: temporary error: OpenAI answered with HTTP 503".

Fix: name the step after the call instead, e.g. `fmt.Errorf("writing the report: %w", err)`.
