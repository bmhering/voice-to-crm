VERDICT: PASS

# Security review 001, round 1

No high or medium findings. The low findings below do not block this task; L1 should be fixed before uploads trigger paid or external calls (003/004).

Method: read the branch diff and the code. `gofmt -l .`, `go vet ./...` and `go test ./...` pass on Windows. Not done: a dependency vulnerability scan (`govulncheck` is not installed), a real power-loss or full-disk test, a run with a real recording.

## Findings

### L1 (low now, likely medium from 003/004): other websites can post uploads to the local server
`internal/api/api.go:49-61`

Binding to `127.0.0.1` does not keep out the user's own browser. A `multipart/form-data` POST needs no CORS preflight, so any web page the user opens may be able to create memos, depending on the browser's local network protection. Today this only fills the disk; later each such memo would cost an OpenAI call and write to HubSpot. The page cannot read the response through a plain cross-origin request.

Fix: wrap the router with the standard library's `http.NewCrossOriginProtection().Handler(r)` (Go 1.25, already the minimum in `go.mod`), with a deny handler that returns the JSON `error`. Add a test that a POST with `Sec-Fetch-Site: cross-site` gives 403 and one without browser headers (`curl`) still gives 202. This does not cover DNS rebinding, which would need a `Host` check.

### L2 (low): a rename can be lost on power failure right after the 202
`internal/memo/store.go:139`

The file is synced, but its directory is not synced after the rename. On Linux, a power loss shortly after the response can leave the memo JSON under its `*.tmp` name. `List` ignores that file without a log line, so a memo whose ID was already sent would silently disappear. The approved spec asks for file sync only, and `build.md` states the gap, so this is not a deviation.

Fix: after the rename, open the directory and call `Sync` on it on non-Windows systems. Alternatively, log leftover `*.tmp` files and audio without JSON at startup (fits 002).

### L3 (low): no write timeout
`cmd/server/main.go:40-45`

Header and body reads have timeouts, but a client that does not read its response can hold a connection and goroutine open. The impact is small on the loopback default and larger if `HOST` is changed.

Fix: set `WriteTimeout` a little above `ReadTimeout` (for example 6 minutes), and a shorter `IdleTimeout` (for example 1 minute).

### L4 (low): the deny rules no longer cover `.env.*` files
`.claude/settings.json:4-13`

The branch removes the rules for `.env.*`, so reading for example `.env.local` is no longer denied. `.gitignore` still keeps such files out of git.

Fix: deny the specific variants that could hold keys (for example `.env.local`, `.env.production`), or state in `CLAUDE.md` that keys may only be in `.env`. This is for the orchestrator or product owner, not the builder.

### L5 (low, accepted in the spec): file type is checked by extension only
`internal/api/api.go:76-81`

A renamed non-audio file is stored. The spec accepts this as a known limit at gate 1. The stored file is never served or executed, so the present risk is only wasted storage. No change required; 003 must handle the rejection by OpenAI as a normal failure.

## Checklist

- **Keys and logs:** OK. The task uses no keys, the diff contains none, and `.env` is ignored and has no commit in the git history. Client errors are generic; details go only to the log.
- **Uploads:** OK apart from L5. `MaxBytesReader` caps the body while it is read (tested), and the exact file limit is checked before storing. At most about 1 MiB of file content per upload stays in memory; the rest goes to a temporary file that the handler removes. Empty files are rejected. Stored names use a random ID and an extension from a fixed list. IDs must match 32 hex characters before any disk access, and traversal attempts are tested.
- **Lost memos:** OK apart from L2. Audio and then JSON are synced and renamed before the ID is returned, and errors remove the files. Memos are found again by a new store on the same directory. The task starts no goroutines or channels of its own.
- **Unbounded memory:** acceptable. `GET /memos` loads all memos; paging is out of scope. There is no limit on parallel uploads or total disk use.
- **Login:** none, as the spec says. Setting `HOST` to a non-loopback address exposes all memos to that network; the README (006) should say so.
- **Untrusted model output:** does not apply yet (003).
- **Duplicate HubSpot writes:** does not apply yet (004).
- **Timeouts on outgoing calls:** does not apply yet; there are no outgoing calls.
