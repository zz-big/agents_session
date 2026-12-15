# DeepSeek Harness fixtures

All records are handwritten with fake paths, prompts, models and IDs. No real
session text is included. The tests compress each line into its own zstd frame,
as DeepSeek Harness appends them, and write the result as
`session.v4.jsonl.zstd`; `/work/example` is the working directory.

- `main.jsonl`: three turns: completed after a successful bash call with a job
  duration, a failed read and two usage records, with injected context messages
  (a skill invocation and a tool registry change among them),
  a queued input copy and a fallback title followed by a generated one; failed
  with an `error` end reason after a model change; open.
- `future.jsonl`: header id that differs from the directory, an unknown record
  type, an unknown context source, unknown input and part types, an unknown
  end reason and a missing one.
- `endings.jsonl`: four turns ended by `aborted`, `interrupted`, `max-tokens`
  and `blocked`.
- `malformed.jsonl`: one bad complete line between valid ones; a test also
  cuts the last frame in half so that it is still being written.
- `image.jsonl`: one prompt with four images: one whose sha256 object the test
  writes under `.dsh/attachments/v1/objects/`, one whose object is absent, one
  whose object does not match its digest, and one that is not a sha256 object; then a read
  whose result carries the first image.
