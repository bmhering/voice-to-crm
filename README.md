# voice-to-crm

[![checks](https://github.com/bmhering/voice-to-crm/actions/workflows/checks.yml/badge.svg)](https://github.com/bmhering/voice-to-crm/actions/workflows/checks.yml)

A small Go backend (Gin) that turns voice memos about customer visits into CRM entries. OpenAI transcribes the recording and writes a short visit report. The program then adds a note and the follow-up tasks to the right company in HubSpot.

This is a demo, not a production system.

```mermaid
flowchart TD
    client([Client]) <-- "recording / status" --> api[API]
    api -- memo ID --> queue[Queue] --> worker[Worker]
    api <--> disk[(Memos on disk)]
    disk <--> worker
    worker <-- "recording / report" --> openai[OpenAI]
    worker -- note and tasks --> hubspot[HubSpot]
```

![The web page with three sample memos: two reports with tasks and one failed memo](docs/screenshot.png)

*The web page with invented sample data.*

## Start

You need Go 1.26 or newer, an OpenAI API key and a HubSpot service key that can read companies and create notes and tasks.

1. Copy `.env.example` to `.env` and fill in both keys.
2. Run `go run ./cmd/server` in the repository root.
3. Open http://127.0.0.1:8080.

`.env.example` also lists the optional settings. The tests need no keys: `go test ./...`

## Try it

**Every memo makes paid OpenAI calls and writes to the real HubSpot account of the key.** A test account is best.

On the page, press Record, talk about a visit to a company that exists in HubSpot, then press Stop and Send. The list shows the status, the report and a link to HubSpot.

Or use `curl` (`curl.exe` in Windows PowerShell):

```
curl -F "audio=@recording.m4a" http://127.0.0.1:8080/memos    # upload, returns the ID
curl http://127.0.0.1:8080/memos/<id>                         # status and report
curl http://127.0.0.1:8080/memos                              # all memos
```

A memo goes from `open` to `processing`, `submitting` and `done`. `failed` means that nothing was written to HubSpot. `manual-check` means that the write may be incomplete. In both cases `reason` says more.

## Key decisions

- **Memos survive a restart.** The client gets an ID only after the memo is on disk. The queue holds only IDs, and unfinished memos continue after a restart.
- **HubSpot writes are not retried**, because that could create duplicates. Only temporary errors while creating the report are. If a write fails or is interrupted, the memo becomes `manual-check`.
- **No guessing of customers.** If no company or more than one matches, the program creates one task "Assign customer" with the whole report.
- **Replaceable services.** The worker knows OpenAI and HubSpot only through two small interfaces, and the tests use fakes behind them.

## Differences to a production design

The flow and the building blocks would stay the same in production. This demo leaves out everything that adds setup but shows nothing new:

| Production | This demo | Why |
|---|---|---|
| Azure Speech, then an OpenAI model | OpenAI for both steps | one key, no Azure setup |
| Azure Service Bus, separate worker process | Go channel and workers in one program | starts with one command |
| PostgreSQL and Blob Storage | files on disk | no database to install |
| The user approves the report first | written to HubSpot directly | shows the whole flow without a stop |
| Mobile app with push message | small web page that refreshes itself | the focus is on the backend |
| Data stays in the EU | OpenAI's standard endpoint | EU processing needs a separate setup at OpenAI |

## Limits

- **No login and no HTTPS.** By default only this computer can reach the program. Do not open it to a network.
- **Data:** recordings, transcripts and all company names of the HubSpot account go to OpenAI. Recordings and reports stay unencrypted in `data/` until you delete them.
- **Size:** 25 MB per recording and 500 companies in HubSpot.
- **Tested by hand** only on Windows and in one browser.

## How it was built

AI agents wrote the code task by task, and I approved every spec and every result. The specs, reviews and known smaller issues are in [`factory/`](factory/).

## License

[MIT](LICENSE)
