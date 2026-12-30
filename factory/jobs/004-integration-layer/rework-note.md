# Rework note (gate 1)

Edit the existing spec.md.

1. The link comes from the `url` field of the HubSpot object: of the matched company from the company list, or of the created assignment task. Remove the account details call (uiDomain, portalId) and the self-built link formats. Without a usable `url`, the link stays empty and the memo is still written. Keep the check that the link is `https` on `hubspot.com` or a subdomain.
2. The four proposals in "Open questions" are accepted, including that after a crash during the write the memo only asks for a check. Write them as decisions and close the section.
3. Update "HubSpot details" with the facts below, read from HubSpot's documentation on 2026-12-28. No API call was made.

## Documented
- `GET /crm/v3/objects/companies` with `properties=name`, `limit`, `after`; next page in `paging.next.after`. Each result has a `url` field ("The URL link to access this object").
- `POST /crm/v3/objects/notes`: `hs_timestamp` required, `hs_note_body` limited to 65,536 characters.
- `POST /crm/v3/objects/tasks`: `hs_timestamp` required and is the due date; `hs_task_subject`, `hs_task_body`, `hs_task_status` (`NOT_STARTED` or `COMPLETED`).
- Associations: `associations` array with `to.id` and `types[]` (`associationCategory` = `HUBSPOT_DEFINED`, `associationTypeId`).
- Authorization with a Bearer token is documented for private app tokens. Rate limit: status 429.

## Not confirmed
- The documentation of service keys, and the exact scopes for creating notes and tasks.
- Whether note and task bodies are shown as HTML.
- Whether the answer to creating a task contains `url`.
- The largest page size of the company list.
