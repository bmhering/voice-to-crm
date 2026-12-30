# Spec 005: Web page

## Goal
Show the flow live: record in the browser, watch the status, read the report and open it in HubSpot. The program serves the page itself.

## Scope
- Record and send a memo.
- Live list of all memos, refreshed every second.
- Report, reason and HubSpot link per memo.

## Out of scope
File picker, audio playback, deleting or repeating memos, paging, login, TLS, a JavaScript test tool, changes to the existing routes or the guard, README (006).

## Design notes
**Server, `internal/api`:** `page.go` plus the folder `web/` with `index.html`, `app.js` and `style.css`, embedded with `embed`. Three fixed routes: `GET /`, `GET /app.js`, `GET /style.css`. `api.New` keeps its signature and the guard runs first. All three answers carry:
- `Content-Security-Policy: default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'`. This stops framing (review 007 L1), inline scripts and external resources.
- `X-Content-Type-Options: nosniff` and `Cache-Control: no-cache`
- a `Content-Type` fixed in the code; Go's lookup by file extension can be wrong on Windows because it uses the registry

**Recording:** buttons Record, Stop and Send.
- `MediaRecorder` uses the first supported type of `audio/webm`, `audio/mp4`, `audio/ogg`. The file name (`memo.webm`, `.mp4` or `.ogg`) follows the type the recorder reports.
- Stop turns the microphone off. Send posts the form field `audio` to `/memos` and is disabled while sending.
- After an error the recording stays in the page and can be sent again by hand, never automatically. If no answer arrived, the message says to check the list first, because a second upload is a second memo.
- Clear messages for: microphone refused or missing, no supported format, and no recording possible because the page is not on `localhost`, `127.0.0.1` or HTTPS. Server errors show the server's `error` text.

**List:** `GET /memos` already returns everything needed, newest first.
- The next request starts one second after the last one ended, so requests never overlap. The list is redrawn only if the answer changed, so selected text and links stay usable.
- If a request fails, the last list stays, a "not reachable" message is shown and polling goes on.
- Each memo shows local time, status, and what is present: customer, contact, summary, tasks with due date, reason, link. A report is also shown for `manual-check`.

**Untrusted text (review 004):** all values are inserted with `textContent`, never as HTML. The link is set only if it starts with `https://`, and opens in a new tab with `rel="noopener noreferrer"`.

## Acceptance criteria
Automated, without keys or internet:
1. The three routes return 200, the embedded file, the right `Content-Type` (HTML, JavaScript, CSS, each UTF-8) and the three headers above with exactly these values.
2. All three routes give 403 for a foreign `Host`. The existing API and guard tests pass unchanged.
3. `GET` on the three routes stores and queues nothing; `POST /` gives 404.
4. The handler returned by `start` serves the page.
5. The embedded files contain no `http://` address, no `https://` address (the bare prefix check in `app.js` is allowed), no inline script, style or event handler, and none of `innerHTML`, `outerHTML`, `insertAdjacentHTML`, `document.write`, `eval`.
6. Uploads named `memo.webm`, `memo.mp4` and `memo.ogg` with `Sec-Fetch-Site: same-origin` give 202.
7. `gofmt -l .` prints nothing; `go vet ./...` and `go test ./...` pass without keys.

The page's behaviour has no automated test. The product owner checks it in a real browser, with invented values for both keys set in the environment (they win over `.env`) and a separate `DATA_DIR`. `build.md` gives the exact commands and hand-written memo files for 10 and 11. With an invented HubSpot key the company list cannot load, so no audio goes to OpenAI; HubSpot is called and refuses.

8. `[manual]` Record, Stop, Send: the memo appears within about two seconds without a reload and later changes to `failed` with a reason. The microphone indicator goes off after Stop.
9. `[manual]` Refusing the microphone shows a clear message. With the program stopped, Send shows an error and keeps the recording; after a restart the list refreshes by itself and Send works.
10. `[manual]` Memo files with status `done` and `manual-check` show report, reason and a working link in a new tab.
11. `[manual]` `<img src=x onerror=alert(1)>` in summary, task title and reason appears as plain text; a `javascript:` link is not shown as a link.
12. `[manual]` A local HTML file with the page in an `iframe` shows no page content.

## Open questions
1. Send is a separate button, so a bad recording can be dropped before it reaches HubSpot. Proposal: accept, instead of sending on Stop.
2. Polling writes one access log line per second and open page. Proposal: accept for a demo.
3. A real `done` memo needs real keys. Proposal: leave it to the product owner's final test in 006.
4. Which browsers must be checked by hand? Proposal: one, the product owner's; `build.md` states the others as untested.
