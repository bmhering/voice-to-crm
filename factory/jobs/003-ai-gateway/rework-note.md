# Rework note (gate 1)

Edit the existing spec.md.

1. The models `gpt-4o-transcribe` and `gpt-4.1-mini` are deprecated (shutdown 2027-02-26 and 2027-01-14). Use `gpt-transcribe` and `gpt-6-luna`.
2. The four proposals in "Open questions" are accepted. Write them as decisions and close the section.
3. Replace the "Unverified" paragraph using the facts below, read from OpenAI's documentation on 2026-12-26. No API call was made.

## Documented
- `gpt-transcribe` works on `POST /v1/audio/transcriptions`, multipart with `file` and `model`. Files up to 25 MB.
- Hints: `prompt` (unstructured context) and `keywords` (literal terms expected in the audio). A keyword must not contain `<`, `>`, CR or LF, otherwise the whole request is rejected. It has `languages` (array) instead of `language`; no language needs to be sent.
- The response has `text` and `languages`.
- Pass the company names as `keywords` (our reading of the documentation's example, not a stated rule).
- `gpt-6-luna` works on `POST /v1/chat/completions`, its model page lists structured outputs.
- Strict schema: every field in `required`, `additionalProperties: false` on every object, root is an object.

## Not confirmed
- The multipart encoding of the `keywords` array in a raw HTTP request.
- `response_format` options of `gpt-transcribe` and the `prompt` length limit.
- A strict `json_schema` example for `gpt-6-luna` on Chat Completions; `finish_reason` and `refusal` in its answer. Its reasoning effort defaults to `medium`.
