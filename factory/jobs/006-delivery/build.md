# Build 006: Delivery (round 2)

## 1. What was built
- `README.md` with the eight sections, and `.env.example`.
- `.github/workflows/checks.yml`: the three checks on pull requests and on pushes to `main`.
- `app.js`: the `beforeunload` warning and the upload limit of 6 minutes.
- Tests: `TestEnvExample` (criterion 1) and `TestPageScript` (criterion 2). Existing tests are unchanged.

## 2. Decisions and trade-offs
- **HubSpot scopes:** as decided at gate 1, the README says what the key must be able to do and that the scope names are not confirmed. The product owner can add them from the working key.
- **No warning while the browser asks for the microphone** (state `starting`), as in the spec. An older unsent recording still triggers it.
- **The README also says** that a variable set in the environment wins over `.env`, even if empty, because this hides a key in `.env`.
- **Actions are pinned to major versions** (`checkout@v6`, `setup-go@v6`), not to commits. The job stops after 10 minutes.

## 3. How to test it by hand
```
gofmt -l . && go vet ./... && go test ./...
```

The line above is for Git Bash. The rest is for Windows PowerShell. First stop any program that already uses port 8080.

**6:** Open the pull request and check that the job `checks` is green.

**7:** From the repository root, after the build is committed:

```
git clone --branch factory/006 . "$env:TEMP\voice-to-crm-fresh"
cd "$env:TEMP\voice-to-crm-fresh"
Remove-Item Env:OPENAI_API_KEY, Env:HUBSPOT_SERVICE_KEY -ErrorAction SilentlyContinue
Copy-Item .env.example .env
go run ./cmd/server
```

Expected: it stops with "OPENAI_API_KEY is missing or empty: set it in .env or in the environment". Fill in only that key and start again: now it names `HUBSPOT_SERVICE_KEY`. Fill in both and follow the README; the program starts. Keep it running for 8 and 9.

**8 and 9, good recording** (costs money and writes to HubSpot): open http://127.0.0.1:8080.
1. Press Record and talk about a visit to a company that exists in the test account, with one task "by Friday". While recording, press F5: the browser asks. Choose to stay.
2. Press Stop, then F5, then try to close the tab: the browser asks both times. Stay.
3. Press Send and wait for "Sent.". F5 does not ask.
4. Expected: `done`. The link opens the company. It has one new note and one task per follow-up.

**9, unknown customer:** record a visit to an invented company and send it. Expected: `done`, customer `unclear`, one new task "Assign customer" with the whole report, no new company, no new note.

**9, broken file:** in a second PowerShell window:

```
Set-Content "$env:TEMP\broken.mp3" 'This is not audio.'
curl.exe -F "audio=@$env:TEMP\broken.mp3" http://127.0.0.1:8080/memos
```

Expected: `failed` with a reason, probably "The AI could not create a report: transcription: OpenAI answered with HTTP 400" (the number is a guess). Nothing new in HubSpot.

**9, OpenAI not reachable:** stop the program with Ctrl+C and start it in the same window:

```
$env:HTTPS_PROXY = 'http://127.0.0.1:9'
$env:NO_PROXY = 'api.hubapi.com'
go run ./cmd/server
```

Send any recording from the page. Expected: `failed` after some seconds with "The AI could not create a report: transcription: temporary error: the connection to OpenAI failed". The program's window shows "AI attempt 1 failed" and "AI attempt 2 failed" before the final `failed`: three attempts. Nothing new in HubSpot.

Afterwards stop the program, close the window so that the proxy settings are gone, and delete `%TEMP%\voice-to-crm-fresh` (it contains the keys and the recordings) and `%TEMP%\broken.mp3`.

## 4. Not tested for real
- **No call to OpenAI or HubSpot was made.** Criteria 6 to 9 are open for the product owner.
- **The Action has never run.** Only its `gofmt` step was tried in Git Bash: it passes here and fails for a badly formatted file. The security review confirmed that the `v6` tags of both actions exist. The Linux code for lock and directory sync has still only been vetted.
- **`app.js`** has only a text check in the automated tests. Once, by a throwaway script, headless Chrome on Windows with a fake microphone ran the page:
  - Against the built program with invented keys and all outgoing calls sent to a dead local proxy: a reload while recording and with an unsent recording asked first; before recording and after Send it did not. Closing the tab was not tried.
  - Against a small fake server that never answers an upload, with the 6 minutes shortened to 4 seconds in the browser: a reload while sending asked first. After the limit the "No answer from the server" message appeared, the recording stayed, and the upload was sent only once. The real 6 minutes were not waited for.
- **The OpenAI outage:** a small Go program confirmed that these two variables send calls for OpenAI to the proxy and calls for HubSpot past it. The full case needs a real key.
- **Other browsers.**

Checks on Windows: `gofmt -l .` prints nothing; `go vet ./...` (also with `GOOS=linux`) and `go test ./...` pass.

## 5. Review findings of round 1
- **Code 1 (must), security L2:** fixed. The README now limits the retries to creating the report and says that nothing is tried again after that.
- **Code 2 (nit):** fixed. The README names `open` and `processing`.
- **Code 3 (nit):** not changed. "A person" names nobody and only describes the process; the reviewer also sees it within the intent of the rule.
- **Security L1:** fixed in the README. The comment in `.env.example` stays short.
- **Security L3:** `timeout-minutes: 10` added. The actions keep their `v6` tags: they are official, and the job has a read-only token and no secrets.

Only the README, the workflow and this file changed in round 2. The browser check above is from round 1; `app.js` is unchanged since then.
