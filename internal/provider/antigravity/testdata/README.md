# Antigravity fixtures

All records are handwritten with fake paths, prompts, models and IDs. No real
session text is included. The test writes each file as
`brain/<session>/.system_generated/logs/transcript_full.jsonl` and builds one
`conversation_summaries.db` for each app, which names the working directory, the
title and the parent session.

- `main.jsonl`: a turn with two parallel calls of which one fails, a command
  sent to the background and a reply; a turn started by the background
  command's end, without a user message; a turn with an API error, a compaction
  and a call that the next prompt interrupts; a completed turn; an open turn.
- `child.jsonl`: a session started by `session-main`, with an untagged prompt.
- `cli.jsonl`: a session of the command line app, which the desktop app's
  summary database lists too.
- `image.jsonl`: one prompt with four images: an uploaded copy, a missing copy,
  a file outside the agent's data and a relative path.
- `future.jsonl`: an unknown record type, an undeclared prompt source and tool
  status, and a tool output without a call.
- `malformed.jsonl`: a truncated record and one without a step index.
