# Backlog

The factory takes its work only from this file.

- Status per task: `todo`, `in progress`, `done`, `needs-human`. Only the orchestrator changes it, together with `board.json`.
- The next task is the first `todo` task whose dependencies are `done`.
- New ideas go under "Later", never straight into the work. Only the product owner moves them up.

---

## 001 API and storage
Status: done | Block: api | Depends on: -

Goal: accept a recording and never lose it.
- `POST /memos` saves the audio to disk, then returns an ID at once
- `GET /memos/{id}` returns status and report, `GET /memos` lists all, newest first
- wrong file types, empty files and files above OpenAI's upload limit are rejected with a clear message

## 002 Queue and worker
Status: done | Block: queue, worker | Depends on: 001

Goal: process memos in the background, with placeholders for AI and CRM.
- several workers run in parallel
- one small interface for AI, one for the CRM
- temporary AI errors are retried, then the memo is "failed" with a reason
- open memos continue after a restart; a memo interrupted while writing to the CRM is not written again but marked for a manual check

## 003 AI gateway
Status: done | Block: aigateway | Depends on: 002

Goal: turn speech into a structured visit report with OpenAI.
- first call: transcription, helped by the known company names
- second call: customer, contact, summary, tasks with due date, in the language of the recording
- the model gets today's date and time zone, so "by Friday" becomes a real date; what was not said stays empty
- the model picks a customer from the company list or answers "unclear"
- broken or incomplete answers are detected
- the company list comes in through an interface, a fixed list is enough here

## 007 Security
Status: done | Block: api | Depends on: 003

Goal: close the open security gaps before delivery.
- other web pages cannot upload through the user's browser (cross-origin protection)
- requests with an unexpected `Host` header are rejected (DNS rebinding)
- `curl` keeps working, and a page served by the program itself can upload (task 005)
- still no login

## 004 Integration layer
Status: done | Block: integration | Depends on: 007

Goal: write the result to HubSpot, on the right customer.
- loads the company list from HubSpot, the code checks the model's choice against it
- match: one note and the tasks on that company
- unclear: one task to assign the customer, with the report in it; no guessing, no new companies
- HubSpot writes are never repeated automatically, because of duplicates; if only a part was written, the memo is marked for a manual check and shows what is missing
- before the first real write: no second write after a power loss or from two programs on the same data folder (review 002, L1 to L3)
- the number of tasks and the text lengths of a report are limited (review 003, L2)

## 005 Web page
Status: done | Block: demo client | Depends on: 004

Goal: show the flow live. The program serves the page itself.
- record in the browser and send
- live list of all memos with status, refreshed every second
- a finished memo shows its report and a link to HubSpot

## 006 Delivery
Status: done | Block: all | Depends on: 005

Goal: anyone can start it in a few minutes, and the whole flow is proven.
- one command to start, clear message if a key is missing
- short README: start, try it, key decisions, known limits (no login, company list only for small accounts), differences to a production design (message broker, approval before writing), one sentence on how the factory was used
- the checks also run as a GitHub Action
- the product owner runs a final test with the real services: good recording, unknown customer, broken file, OpenAI not reachable; the results go to `decision.md`

---

## Later (not now)

login, database, a real message broker, mobile app, push, approval before writing
