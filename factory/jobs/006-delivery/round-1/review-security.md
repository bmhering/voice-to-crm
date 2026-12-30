VERDICT: PASS

# Security review 006, round 1

No high or medium findings. The workflow has read-only rights and no secrets, `.env.example` holds no values, and the README's data and security statements match the code. The three low findings do not block this task.

## Findings

### L1 (low): the README does not say what an open `HOST` can cost
`README.md`, "Data and security" (also the comment in `.env.example:5`)

It says that everyone on the network can read and upload memos. It does not say that each upload makes paid OpenAI calls and writes to HubSpot with the owner's keys, nor that the number of uploads is not limited (cost, disk space). A reader can underestimate the setting.

Fix: add one sentence, for example "Every upload costs money and writes to HubSpot, and the number of uploads is not limited."

### L2 (low): one retry statement is too broad
`README.md`, "Key decisions", fourth point; `internal/integration/submit.go:63`

The README says that temporary errors before the first write are tried up to three times. That is true for the AI step, including its company list. `Submit` loads the company list again before its first write, and a temporary error there is not retried: the memo becomes `manual-check` with "nothing was written". The behaviour is safe (no duplicates); only the sentence is wrong.

Fix: "Temporary errors while the report is being created are tried up to three times."

### L3 (low): actions are pinned to a movable tag, and the job has no time limit
`.github/workflows/checks.yml:13,15,16`

A tag such as `v6` can be moved to other code. The effect is small: official actions, a read-only token and no secrets. Without `timeout-minutes`, a hanging test runs until GitHub's default limit of 6 hours.

Fix: optional for a demo. Pin to commit hashes with the version as a comment, and add `timeout-minutes: 10`.

## Checks by topic

- **Workflow:** OK. `pull_request` and not `pull_request_target`, so code from a fork gets no secrets. `permissions: contents: read`, no `secrets`, no input from the pull request in a shell line. The tag `v6` exists for both actions (checked with `git ls-remote`; `build.md` had left this open).
- **`.env.example`:** OK. Both keys are empty and the optional settings are comments, so the default stays loopback. An unchanged copy stops the program at the missing key. The new test reads only this file, never `.env`, and prints a length instead of a value.
- **Keys and logs:** OK. `.env` is ignored, and the git history of all local branches has no `.env` and no text that looks like an OpenAI or HubSpot key (pattern search). No new log lines.
- **README, data:** OK. All company names go to OpenAI as keywords and for the report. Recordings and reports are plain files, and no code deletes a stored memo. Loopback is the default, also with an empty `HOST`.
- **README, other security limits:** OK. File type by name only, 25 MB, 500 companies, one program per `DATA_DIR` and `manual-check` all match the code. See L2 for the one exception.
- **Duplicate uploads:** OK. After the 6 minutes nothing is sent again by itself. The recording stays, and the message says to check the list first because a second upload is a second memo. The server may still finish an upload that the page has given up; the message covers this. The limit is above the server's `ReadTimeout`, so the server gives up first on a slow upload.
- **Lost recordings:** OK, closes L1 and L2 of review 005. The warning covers `recording`, `stopping`, `sending` and an unsent recording. A crash of the browser still loses it, which a page like this cannot prevent.
- **Manual test steps:** OK. The outage test keeps HubSpot calls off the proxy, and `build.md` tells the tester to delete the clone with the keys and recordings afterwards.
- **Uploads on the server, untrusted model output, HubSpot writes, restart, error messages, timeouts of outgoing calls:** no server code changed in this task, so the earlier reviews still apply.

## How this was checked

Diff and the code it describes read. `gofmt -l .` prints nothing; `go vet ./...` (also with `GOOS=linux`) and `go test -count=1 ./...` pass on Windows. Not tested: the workflow on GitHub, the Linux tests, the page in a browser, and any call to OpenAI or HubSpot. The program was not started.
