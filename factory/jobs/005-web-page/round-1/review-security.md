VERDICT: PASS

# Security review 005, round 1

No high or medium findings. The page inserts untrusted text only as text, cannot be framed and never repeats an upload by itself. The three low findings do not block this task.

## Findings

### L1 (low): a reload or a closed tab drops an unsent recording without a warning
`internal/api/web/app.js:24` (`recording` is only in memory)

Until the server returns an ID, the page holds the only copy of the memo. An accidental reload, also during recording or sending, loses it silently. `build.md` states this as a known trade-off.

Fix: add a `beforeunload` listener that calls `event.preventDefault()` while `state` is `recording`, `stopping` or `sending`, or `recording !== null`.

### L2 (low): the upload has no time limit
`internal/api/web/app.js:128`

The list request is given up after 10 s, but the upload is not. If the server accepts the connection and then hangs, the page stays in `sending` with all buttons disabled. The only way out is a reload, which loses the recording (L1). The server's `ReadTimeout` of 5 minutes limits receiving the upload, but not the answer.

Fix: pass `signal: AbortSignal.timeout(...)` with a value above the server's 5 minutes, for example 6 minutes. The existing `catch` already shows the right message, including the warning about a second memo.

### L3 (low): polling multiplies log lines and disk reads
`internal/api/web/app.js:171`, `internal/memo/store.go:134`

Each open page makes the server read all memo files and write one access log line per second. One unreadable memo file adds another log line each time. The access log line was accepted at gate 1; the extra line for a bad file was not mentioned there. No effect on correctness, only on log size.

Fix: none needed for a demo. Later, leave `GET /memos` out of the access log.

## Checks by topic

- **Untrusted text in the page:** OK. Every value goes through `element()`, which uses `textContent`; `data-status` is set through `dataset`. Tested in headless Chrome with `<img onerror>`, `</li>` and `<script>` in customer, contact, summary, task title, due date and reason: all appeared as plain text and no element was created.
- **Link:** OK. Only `https://` is accepted, with `noopener noreferrer`. A `javascript:` link was not shown, and a quote in the link did not break out of the attribute. The page does not check the host; the integration layer does that (review 004).
- **CSP:** OK. No inline code, no `unsafe-*`, no external source. `default-src 'none'` with `connect-src 'self'` also blocks `fetch` to other hosts. Sent on all three page routes.
- **Framing:** OK, closes review 007 L1. Chrome refused to show the page in a frame of a local file because of `frame-ancestors 'none'`. The JSON and error answers do not carry the header, which is harmless because they have nothing to click.
- **Guard:** OK. It runs before the page routes. A foreign `Host` on `/app.js` and a cross-site upload both gave 403 on the running program.
- **Duplicate uploads and HubSpot writes:** OK. There is no automatic resend. Send is disabled before the request starts, so a double click sends once. A sent recording is cleared. Without an answer, the page asks to check the list first. A manual second upload is still a second memo, as the spec says. No change to the worker or the HubSpot calls.
- **Uploads:** no change on the server. Size limit while reading, extension list, empty files and generated file names are as reviewed in 001. The type is still checked by name only, not by content; the browser recording is untrusted in the same way as any other upload.
- **Lost memos:** OK on the server; audio and memo are on disk before the ID is returned. In the page the recording is kept after every error. See L1 and L2 for the remaining cases.
- **Keys and logs:** OK. No key in the diff, the page or the answers. `.env` is ignored and not committed. `build.md` uses only invented keys.
- **Error messages:** OK. The page shows only the server's fixed `error` texts or a status code, also as plain text.
- **Embedded files:** OK. Three fixed routes with fixed content, no path taken from the request, so no traversal.
- **Timeouts, memory:** list requests never overlap and end after 10 s. A very long recording grows in browser memory only; the server refuses more than 25 MB. No new outgoing server calls.
- **Model output schema and customer check:** not changed in this task.

## How this was checked

Code and diff read; `gofmt -l .`, `go vet ./...` and `go test ./...` pass. The built program ran with invented keys, a separate data folder outside the repository and a dead proxy, and was stopped afterwards. Rendering and framing were checked with headless Chrome on Windows. Not tested: recording and sending with a microphone, other browsers, and L2 against a hanging server (from reading the code only).
