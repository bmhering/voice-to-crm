VERDICT: PASS

# Code review 004, round 1

No `must` findings.

## Checks run (on Windows)
- `gofmt -l .` prints nothing.
- `go vet ./...` passes, also with `GOOS=linux`, `darwin` and `windows`.
- `go test -count=1 ./...` and `go test -race -count=1 ./...` pass.

## Acceptance criteria
- 1 to 12: implemented, and covered by tests of behaviour and failure cases that use a local fake, fake keys and temporary directories. The second half of criterion 10 is covered by `TestFailedSaveStopsWorkOnTheMemo` in `internal/worker/worker_test.go`.
- 13: fulfilled (see above).
- 14 and 15: manual, not run in this review. Linux and macOS lock and directory sync were only vetted, not executed, as `build.md` states.

Nothing beyond the spec that is worth removing was found.

## Findings

1. `nit` `cmd/server/main_test.go:152` (in `TestLoadConfigNeedsTheKeys`): `os.Setenv(key, " ")` is used where `t.Setenv` is the usual form, and it needs a comment to explain why it is safe.
   Fix: `t.Setenv(key, " ")`. The following `os.Unsetenv(key)` can stay.

2. `nit` `internal/memo/disk_unix.go:1`: the tag `!windows` also selects platforms where `unix.Flock` or a directory sync may not be available (for example Solaris, AIX, Plan 9, wasm). The spec names only Linux, macOS and Windows.
   Fix: use `//go:build linux || darwin`, or leave it as it is if other Unix systems such as the BSDs should keep building.
