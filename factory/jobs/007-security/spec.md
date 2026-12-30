# Spec 007: Security

## Goal
Web pages from elsewhere can neither upload memos nor read them through the user's browser. `curl` and the program's own page keep working, without a login.

## Scope
- Uploads from other origins are rejected (review 001 L1, review 003 L1).
- Requests with an unexpected `Host` header are rejected (DNS rebinding).

## Out of scope
Login, TLS, CORS headers, rate limits, new settings; the web page (005); the README note that a non-loopback `HOST` exposes all memos to that network (006).

## Design notes
**`internal/api`:** `New(store, queue, host string)`, where `host` is the configured `HOST`. `cmd/server` passes `cfg.host` through `start`. One small Gin middleware, after logger and recovery, runs both checks before any handler and before the body is read. No new dependency.

1. **Host check, all methods.** The port is ignored, so port forwarding works. Names are compared without case and without a trailing dot. Allowed are:
   - `localhost`
   - any IP address, IPv4 or IPv6 in brackets
   - the configured `HOST`, if it is a name

   Everything else, including an empty value, is rejected.
2. **Cross-origin check.** `http.CrossOriginProtection` from the standard library, through its `Check` method, without trusted origins or bypass patterns. It uses `Sec-Fetch-Site`, or else compares `Origin` with `Host`. GET requests always pass: they change nothing, and without CORS headers another origin cannot read the answer. Requests without both headers (`curl`) pass.

Both checks are needed: after DNS rebinding the browser regards the foreign page as same-origin, so only the `Host` header gives it away.

**Why any IP address is allowed:** rebinding needs a name whose DNS the attacker controls; with an IP address in the URL there is no name to rebind. This also covers a changed `HOST`:

| `HOST` | Reachable as |
|---|---|
| default `127.0.0.1` | `localhost`, `127.0.0.1` |
| `0.0.0.0` or `::` | `localhost`, every IP address of the machine; not its name |
| a LAN address | that address |
| a name, e.g. `memo-pc` | that name, its IP address |

The Host check is not access control: with a non-loopback `HOST`, anyone on that network can still use the API.

**Errors:** 403 with the usual JSON `error`. The Host message says what is allowed (`localhost`, an IP address or the name set in `HOST`) and does not repeat the received value. The cross-origin message says that uploads from other web pages are not allowed.

**Existing tests:** `httptest.NewRequest` sends `Host: example.com`, so the test helpers pass `example.com` as `host`. Existing assertions stay unchanged.

## Acceptance criteria
Automated, without keys or internet. "Rejected" means 403, only a JSON `error`, nothing stored and nothing queued.
1. An otherwise valid `POST /memos` is rejected with `Sec-Fetch-Site: cross-site` or `same-site`, and, without that header, with a foreign `Origin`, `Origin: null`, or the right host on another port.
2. The same upload gives 202 without browser headers (`curl`), with `Sec-Fetch-Site: same-origin`, and with only an `Origin` that matches `Host`.
3. With `HOST` = `127.0.0.1`, these `Host` values are accepted: `localhost:8080`, `LOCALHOST`, `localhost.`, `127.0.0.1:8080`, `127.0.0.1`, `[::1]:8080`, `[::1]`.
4. With the same `HOST`, these are rejected: `evil.example:8080`, `localhost.evil.example`, `127.0.0.1.evil.example`, and an empty value. This holds for `POST /memos`, `GET /memos`, `GET /memos/{id}` and an unknown path, also with `Sec-Fetch-Site: same-origin`.
5. With `HOST` = `0.0.0.0`, `192.168.1.20:8080` and `localhost:8080` are accepted; `memo-pc:8080` and `evil.example` are rejected.
6. With `HOST` = `memo-pc`, `memo-pc:8080` and `MEMO-PC` are accepted; `evil.example` is rejected.
7. The handler returned by `start` applies the `HOST` it was given: a configured name is accepted, a foreign name is rejected.
8. A rejected upload's body is not read by the handler.
9. `gofmt -l .` prints nothing; `go vet ./...` and `go test ./...` pass without keys.
10. `[manual]` With the program running, the product owner submits a file from a local HTML form (opened from disk) to `http://127.0.0.1:8080/memos` and gets 403, with no new memo in the list; `curl http://localhost:8080/memos` still works. No OpenAI call is made. An upload from the program's own page in a real browser can only be checked in 005.

## Open questions
1. With `HOST=0.0.0.0`, the machine's name is rejected; use its IP address or set `HOST` to the name. Proposal: accept this instead of adding a setting for allowed names.
2. Two low findings are still open but not in this backlog task: the missing `WriteTimeout` (review 001) and the misleading error for a key with a control character inside (review 003 L3). Proposal: leave them out here; the product owner decides whether to add them.
