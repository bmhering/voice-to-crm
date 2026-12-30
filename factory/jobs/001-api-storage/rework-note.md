# Rework note (gate 1)

Edit the existing spec.md. Apply only these points and change nothing else.

1. Add `flac` and `ogg` to the allowed types.
2. `HOST`, `PORT` and `DATA_DIR` can be set by environment variables, with defaults `127.0.0.1`, `8080` and `data`. Add an acceptance criterion with a test for the defaults.
3. If two memos have the same `createdAt`, sort by `id`, so the order is always the same.
4. Close the open questions: the limit of 25,000,000 bytes is confirmed, and checking only the extension is accepted as a known limit.
5. State that the 25 MB limit and the type list are checked against OpenAI's speech-to-text documentation (confirmed by the product owner). This replaces the remark that they were not checked. No live API test has been made.
