# Spec 006: Delivery

## Goal
Someone new to the project can start it in a few minutes, and the whole flow is proven with the real services.

## Already there, no change
- One command: `go run ./cmd/server`, run from the repository root.
- A missing or empty key stops the program with a message that names the variable and says where to set it (tested by `TestLoadConfigNeedsTheKeys`). With both keys missing, only the first is named.

## Scope
- `README.md` (today only a title) and `.env.example`
- GitHub Action with the three checks
- Web page: a warning before an unsent recording is lost, and a time limit for the upload (`note.md`)
- Final test by the product owner

## Out of scope
New settings, Docker, release builds, deployment, a JavaScript test tool, everything under "Later". Other open low findings and nits from the reviews stay as they are.

## Design notes
**README:** short, neutral wording: a demo prototype, not for production. No mention of a person. Only facts that match the code; untested things are called untested. Sections:
1. **What it does:** two or three sentences and the flow.
2. **Start:** Go version from `go.mod`, copy `.env.example` to `.env`, fill in both keys, the one command, then `http://127.0.0.1:8080`. The optional `HOST`, `PORT` and `DATA_DIR` with their defaults. How to run the tests without keys.
3. **Try it:** record in the page; the same with `curl` (upload, one memo, list); the meaning of the six statuses. It says that this makes paid OpenAI calls and writes to the real HubSpot account, so a test account is best.
4. **Key decisions:** ID only after the memo is on disk; the queue holds only IDs; two small interfaces; HubSpot writes never repeated, `manual-check` instead; an unclear customer gives an assignment task, no guessing.
5. **Data and security:** recordings, transcripts and **all company names of the HubSpot account** go to OpenAI. Recordings and reports stay unencrypted in `DATA_DIR` and are never deleted by the program. No login: a non-loopback `HOST` lets everyone on that network read and upload memos, over plain HTTP.
6. **Known limits:** no login; at most 500 companies; 25 MB per recording; one running program per `DATA_DIR`; file type checked by name only; after a passing disk error a memo waits until the next restart; on Linux and macOS a power loss right after the very first start can lose the new data directory.
7. **Differences to a production design:** message broker, approval before writing, login, database.
8. **How it was built:** one sentence on the software factory in `factory/`.

**`.env.example`:** both key names with empty values, and the three optional settings as comments. `.gitignore` already allows this file.

**GitHub Action:** `.github/workflows/checks.yml`, on pull requests and on pushes to `main`. One job on `ubuntu-latest`, `permissions: contents: read`, Go version from `go.mod`, no secrets, only the official `checkout` and `setup-go` actions. Steps: `gofmt -l .` (fails and shows the files if anything is printed), `go vet ./...`, `go test ./...`. This also runs the Linux code for lock and directory sync, which was only vetted so far.

**Web page, `app.js`:**
- A `beforeunload` listener calls `event.preventDefault()` while the state is `recording`, `stopping` or `sending`, or while `recording` is not `null`. Otherwise there is no warning.
- The upload gets `AbortSignal.timeout` with 6 minutes, above the server's `ReadTimeout` of 5 minutes; a comment names this link. After the limit the existing "No answer from the server" message appears, the recording stays, and nothing is sent again by itself.

## Acceptance criteria
Automated, without keys or internet:
1. `.env.example`, loaded with `loadEnv` while both keys are unset, gives no error and empty keys, so `loadConfig` fails and names `OPENAI_API_KEY`.
2. Every `fetch` in `app.js` has an `AbortSignal.timeout`, and `app.js` registers `beforeunload` (text check in `page_test.go`). The existing page tests pass unchanged.
3. `gofmt -l .` prints nothing; `go vet ./...` and `go test ./...` pass without keys.

Checked by reading, in the reviews:

4. The README has all eight sections, every statement and command matches the code, and the wording rules above are met.
5. The workflow has the triggers, permissions and steps above and uses no secrets. The upload limit is longer than `ReadTimeout`. It is not tested against a hanging server.

By the product owner:

6. `[manual]` The Action is green on the pull request.
7. `[manual]` A fresh clone starts by following only the README. Without keys, the program stops and names the missing one.
8. `[manual]` Reload or close the tab while recording, and with an unsent recording: the browser asks first. After a successful Send it does not ask.
9. `[manual]` Final test with the real services and the HubSpot test account. `build.md` gives the exact steps; the orchestrator records the results in `decision.md`:
   - **Good recording:** `done`, one note and the tasks on the right company, the link opens it.
   - **Unknown customer:** `done`, one task "Assign customer" with the report, no new company.
   - **Broken file** (a text file renamed to `.mp3`): `failed` with a reason, nothing new in HubSpot.
   - **OpenAI not reachable:** `failed` after three attempts, the reason names the connection to OpenAI, nothing new in HubSpot. Way: start with `HTTPS_PROXY=http://127.0.0.1:9` and `NO_PROXY=api.hubapi.com` in the environment, so only HubSpot is reachable. Going offline would fail earlier, at the HubSpot company list.

## Open questions
1. **HubSpot scopes:** the README should name the scopes the key needs, but they were never confirmed (spec 004). Proposal: the product owner reads them from the working key; until then the README says what the key must be able to do (read companies, create notes and tasks) and that the exact scope names are not confirmed.
2. **`.env.example`** is not named in the backlog. Proposal: accept, it makes the start easier.
