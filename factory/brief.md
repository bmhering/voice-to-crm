# Product brief

**Goal:** a small Go backend with Gin that receives audio, sends it to an LLM API and submits the result directly to another API. Short README, easy to spin up, no overengineering.

## Architecture
- Modular monolith, one program.
- Building blocks: `api`, `queue`, `worker`, `aigateway`, `integration`.
- The worker knows OpenAI and HubSpot only through two small interfaces (AI, CRM).

## Flow
1. The API saves a memo to disk and answers at once with an ID.
2. The queue (a Go channel) holds only IDs.
3. Several workers let OpenAI write a visit report and submit it to HubSpot.
4. The client asks for the status.

## Constraints
- No database, Redis or cloud services.
- Keys only in `.env`, never committed. Tests need no keys and no internet.

## HubSpot facts (tested with the real API)
- API v3.
- Association type **190**: note to company.
- Association type **192**: task to company.
