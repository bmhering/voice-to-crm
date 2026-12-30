# Build 005: Web page (round 1)

## 1. What was built
- `internal/api/page.go`: the routes `GET /`, `GET /app.js` and `GET /style.css` with embedded files and the fixed headers. `api.go` only registers them; the guard runs first.
- `internal/api/web/`: `index.html`, `app.js`, `style.css`.
- `internal/api/page_test.go` and one test in `cmd/server/start_test.go` for criteria 1 to 6.

## 2. Decisions and trade-offs
- **Pressing Record replaces an unsent recording**, but only once the new one has started. If the microphone fails, the old one stays.
- **If the recording ends without Stop** (for example, the microphone is unplugged), the part so far is kept and the page says so.
- **A list request is given up after 10 s**, otherwise one hanging request would end the polling.
- **If the server answers the list request with an error**, the page shows that error instead of "not reachable".
- **A link that is not `https://` is left out**, without a notice.
- **No limit while recording.** The server refuses more than 25 MB with a clear message. Far above that, it may close the connection first; the page then shows "No answer from the server".
- **A reload drops an unsent recording**, without a warning.

## 3. How to test it by hand
```
gofmt -l . && go vet ./... && go test ./...
```

The line above is for Git Bash. The rest is for Windows PowerShell, in the repository root. The invented keys win over `.env`. Prepare the memo files for criteria 10 to 12:

```
$env:DATA_DIR = "$env:TEMP\voice-to-crm-check"
New-Item -ItemType Directory -Force $env:DATA_DIR | Out-Null
$a = 'a' * 32; $b = 'b' * 32; $c = 'c' * 32
Set-Content -Encoding ascii "$env:DATA_DIR\$a.json" ('{"id":"' + $a + '","status":"done","createdAt":"2026-01-01T10:00:00Z","report":{"customer":"Test GmbH","contact":"Erika Example","summary":"Talked about the new contract.","tasks":[{"title":"Send the offer","dueDate":"2027-01-15"},{"title":"Call back","dueDate":""}]},"crmLink":"https://app.hubspot.com/"}')
Set-Content -Encoding ascii "$env:DATA_DIR\$b.json" ('{"id":"' + $b + '","status":"manual-check","createdAt":"2026-01-02T10:00:00Z","report":{"customer":"Test GmbH","contact":"","summary":"Second visit.","tasks":[{"title":"Send samples","dueDate":""}]},"reason":"written: note; unknown, may exist: task 1 of 1","crmLink":"https://app.hubspot.com/"}')
Set-Content -Encoding ascii "$env:DATA_DIR\$c.json" ('{"id":"' + $c + '","status":"manual-check","createdAt":"2026-01-03T10:00:00Z","report":{"customer":"unclear","contact":"","summary":"<img src=x onerror=alert(1)>","tasks":[{"title":"<img src=x onerror=alert(1)>","dueDate":""}]},"reason":"<img src=x onerror=alert(1)>","crmLink":"javascript:alert(1)"}')
Set-Content -Encoding ascii "$env:DATA_DIR\frame.html" '<p>Frame below:</p><iframe src="http://127.0.0.1:8081/" width="600" height="400"></iframe>'
```

Start the program in the same window:

```
$env:PORT = '8081'
$env:OPENAI_API_KEY = 'invented'
$env:HUBSPOT_SERVICE_KEY = 'invented'
go run ./cmd/server
```

Open http://127.0.0.1:8081/.

- **8:** Record, Stop, Send. The memo appears by itself and changes to `failed`; the microphone indicator goes off after Stop.
- **9:** Refuse the microphone and press Record. Allow it again, record, stop the program with Ctrl+C, press Send: error, and the recording stays. Run `go run ./cmd/server` again: the list refreshes, Send works.
- **10:** The two "Test GmbH" memos show report and link, the `manual-check` one also a reason. The link opens HubSpot in a new tab.
- **11:** The "unclear" memo shows the `<img ...>` text three times and no link.
- **12:** `start "$env:DATA_DIR\frame.html"`. The frame shows no page content.

Afterwards close the window, so that the invented keys are gone, and delete `%TEMP%\voice-to-crm-check`.

## 4. Not tested for real
- **No real microphone and no person at the browser.** Criteria 8 to 12 are still open for the product owner.
- **What was checked:** the built program with invented keys in an empty folder, and headless Chrome on Windows with Chrome's fake microphone, controlled by a throwaway script. Outgoing calls went to a dead local proxy, so neither HubSpot nor OpenAI was reached. The steps of 8, 9, 11 and 12 behaved as described, including a refused microphone and a restart. For 10, report, reason and link attributes were right; the link was not clicked. The message for a page that is not on localhost or HTTPS also appeared. The microphone indicator was not visible there, but the audio track had ended.
- **Other browsers** (Firefox, Safari, Edge, phones). Only `audio/webm` was recorded; `audio/mp4` and `audio/ogg` were never recorded.
- **Whether OpenAI accepts a recording made by the browser**, and a real `done` memo. That needs real keys (006).
- **HubSpot's refusal of an invented key.** In the check above the connection failed instead, so the reason will read differently.
- **Long recordings** near the 25 MB limit.

Checks on Windows: `gofmt -l .` prints nothing; `go vet ./...` (also with `GOOS=linux`) and `go test -race ./...` pass.
