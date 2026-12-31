# voice-to-crm

[![checks](https://github.com/bmhering/voice-to-crm/actions/workflows/checks.yml/badge.svg)](https://github.com/bmhering/voice-to-crm/actions/workflows/checks.yml)

A small Go backend with Gin that receives a voice memo about a customer visit, sends it to OpenAI and submits the result directly to HubSpot. This is a demo.

<p align="center">
  <img src="docs/screenshot.png" width="600" alt="Web page with the record buttons and a finished sample memo: report, tasks and a link to HubSpot">
</p>

## How it works

```mermaid
flowchart TD
    client(["<b>Web page</b><br>records, shows status"])
    api["<b>API</b><br>receives the audio,<br>answers at once with an ID"]
    queue["<b>Queue</b><br>Go channel,<br>holds only IDs"]
    disk[("<b>Disk</b><br>recordings, reports")]
    worker["<b>Worker</b><br>runs every step,<br>up to 3 memos at once"]
    ai["<b>AI gateway</b><br>sends the audio to OpenAI,<br>checks the report"]
    crm["<b>Integration</b><br>finds the company,<br>submits note and tasks"]
    openai(["OpenAI"])
    hubspot(["HubSpot"])

    client <-- "recording / status" --> api
    api -- "ID" --> queue
    api <-- "recording / report" --> disk
    queue -- "ID" --> worker
    disk <-- "recording / report" --> worker
    worker <-- "recording / report" --> ai
    worker -- "report" --> crm
    ai <--> openai
    crm <--> hubspot
```

- **Receive:** the API saves the recording to disk, puts its ID in the queue and answers at once.
- **Process:** the worker takes the ID, and the AI gateway lets OpenAI transcribe the recording and write a visit report.
- **Submit:** the integration writes the report directly to the right company in HubSpot, as a note and tasks.
- **Follow:** the web page asks the API for the status and shows the finished report.

### How the parts communicate

| Between | How |
|---|---|
| Web page and API | HTTP: uploads the audio, then asks for the status every second (JSON) |
| API and worker | Go channel with the memo ID; the recording itself is on disk |
| Worker, AI gateway and integration | Go function calls through two small interfaces, one for AI and one for the CRM |
| AI gateway and OpenAI | HTTPS: audio in, text back; then text in, report back as JSON with a fixed schema |
| Integration and HubSpot | HTTPS: reads the companies, creates the note and tasks (JSON) |

Everything except OpenAI and HubSpot runs in one Go program.

## Start

You need Go 1.26 or newer, an OpenAI API key and a HubSpot service key that can read companies and create notes and tasks.

1. Copy `.env.example` to `.env` and fill in both keys.
2. Run `go run ./cmd/server`.
3. Open http://127.0.0.1:8080, record a memo and send it.

Every memo costs OpenAI credit and writes to the real HubSpot account, so use a test account.

The API also works without the page: `POST /memos` with a file in the field `audio`, then `GET /memos/<id>`.

The tests need no keys: `go test ./...`

## Key decisions

- **No memo gets lost.** It is on disk before the client gets an ID, and waiting memos continue after a restart.
- **No duplicates in HubSpot.** Writes are never retried. If one fails, the memo is marked `manual-check`.
- **No guessing.** If the company is unclear, HubSpot gets one task "Assign customer" with the whole report.

## Demo or production

| | This demo | Production |
|---|---|---|
| Access | no login, local only | login and HTTPS |
| Storage | files on disk, unencrypted | database and blob storage |
| Queue | Go channel | message broker |
| Report | goes straight to HubSpot | approved by the user first |

Recordings and all company names in HubSpot are sent to OpenAI. The limits are 25 MB per recording and 500 companies.

## How it was built

AI agents wrote the code task by task, and I approved every spec and result. Specs and reviews are in [`factory/`](factory/).

[MIT license](LICENSE)
