VERDICT: PASS

# Security review 007, round 1

No high or medium findings. The cross-origin gap (review 001 L1, review 003 L1) and the DNS rebinding gap are closed in code. One low point is for task 005.

Method: read the branch diff, the code it touches, Gin's routing code (v1.12.0) and `CrossOriginProtection.Check` in the installed Go 1.27.5. On Windows, `gofmt -l .` prints nothing, and `go vet ./...` and `go test -race -count=1 ./...` pass. A throwaway test outside the repository sent raw requests over TCP to the real handler with a fake queue.

Not done: a real browser, real DNS rebinding, a start of the program, any call to OpenAI, a dependency vulnerability scan (`govulncheck` is not installed). Criterion 10 is still open for the product owner. `.env` was not read.

## Findings

### L1 (low, for 005): another web page could show the program's own page in a frame
`internal/api/guard.go:15-26`

GET requests from other origins pass, as the spec wants. This is harmless today, because the API only returns JSON. Once 005 serves a page, a foreign page could put it in a frame and trick the user into clicking its buttons (clickjacking). Requests from inside that frame are same-origin, so this guard does not stop them.

Fix, in 005: send `Content-Security-Policy: frame-ancestors 'none'` with the page.

## Checked in this task

- **Order:** OK. The guard runs before every handler, including the 404 handler, and before the body is read. Turning off Gin's trailing-slash redirect is needed: in Gin's code that redirect is sent before any middleware. The other redirect (`RedirectFixedPath`) is off by default.
- **Host check, raw requests:** OK. 403 for: no `Host` in HTTP/1.0, a foreign host in an absolute request URL with `Host: localhost`, `localhost:evil.example`, `evil.example:127.0.0.1`, `localhost..`, `[evil.example]`, a foreign `Host` with `X-Forwarded-Host: localhost`, and the paths `//memos` and `/memos/a/`. Go itself answers 400 to two `Host` headers and to `evil@localhost`.
- **`OPTIONS *`:** Go answers this with an empty 200 before the handler is called, also for a foreign `Host`. It reveals nothing and changes nothing.
- **Any IP address allowed:** OK. The reasoning in the spec holds, since rebinding needs a name.
- **Cross-origin check:** OK. No trusted origins and no bypass patterns. The only route that changes something is a POST, so letting GET, HEAD and OPTIONS pass is safe. This must stay true: later routes must not change anything on GET. There are no CORS headers, and a preflight gets 404.
- **Plain HTTP on a LAN address:** browsers may leave out `Sec-Fetch-Site` there; the comparison of `Origin` with `Host` then applies.
- **Large rejected upload:** OK. A cross-site POST announcing 26 MB got its 403 at once and the connection was closed.
- **Limit, accepted in the spec:** this is not access control. With a non-loopback `HOST`, everyone on that network can read and upload memos. 006 must say so in the README.

## Checklist

- **Keys and logs:** OK. The diff contains no key and no new log line. `.env` is ignored and not tracked.
- **Error messages:** OK. Both are fixed texts; the received `Host` is not repeated and the library's error is not passed on.
- **Uploads:** size limit, empty-file check and file names are unchanged. The type is still checked by extension only, as accepted in 001.
- **Untrusted model output:** does not apply, not touched. The limits on report size (review 003 L2) are planned for 004.
- **Duplicate HubSpot writes:** does not apply yet; the CRM is still a placeholder. L1 to L3 of review 002 are planned for 004.
- **Lost memos:** OK. Storing before the ID is returned, recovery and the queue are unchanged. A rejected upload gets a 403, stores nothing and queues nothing.
- **Goroutines, channels, memory:** OK. Nothing new is started or kept per request.
- **Timeouts on outgoing calls:** does not apply, no outgoing call is added.
- **Still open by decision at gate 1:** the missing `WriteTimeout` (review 001) and the misleading error for a key with a control character (review 003 L3).
