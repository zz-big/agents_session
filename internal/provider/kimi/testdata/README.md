# Kimi fixtures

All records are handwritten with fake paths, prompts, models and IDs. No real
session text is included. Each wire file is placed with a `state.json` that the
tests write in both formats seen on disk: `workDir` with ISO times and `cwd`
with millisecond times; `/work/example` is the working directory.

- `main.jsonl`: four turns: completed by `end_turn` with think, text, a
  successful and a failed tool call and two usage records; interrupted by
  `turn.cancel` after a steering input and a pending call; completed by
  `end_turn` and `turn.ended` with an ISO time and a second model; open.
  Protocol 1.5 records carry integer `turnId` values at the top level, as on
  disk; loop events carry string ones. Ignored records (`metadata`, `config.update`, `usage.record`,
  `context.append_message`, `prompt.completed`) are mixed in.
- `future.jsonl`: an unknown record type, an unknown loop event, unknown input
  and part types, an unknown finish reason and an unknown end reason.
- `title.jsonl`: a title run (`ctitle-…`) whose text parts form the title of
  the conversation that its `runId` names; it is used for `conv-main` (generated
  title), for `conv-future` (whose custom title wins) and for a stray run whose
  conversation is absent.
- `malformed.jsonl`: one bad complete line, one real prompt and a partial suffix.
- `image.jsonl`: a prompt with five `<attachment>` tags (a queued image the
  test writes under `kimi-desktop/message-queue-assets/`, a retired one, an
  image elsewhere, a document and an archive in the user's downloads) and a `ReadMediaFile` result with a `kimi-file://` image the
  test writes under the session's `media/` and one that is absent.
