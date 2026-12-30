# Pi fixtures

All records are handwritten with fake paths, prompts, models and IDs. No real
session text is included.

- `main.jsonl`: v3 session with `model_change` and `thinking_level_change`, a
  completed turn with thinking, two tool calls (one succeeding with duration,
  one failing with an inline image), usage, two `session_info` titles, a
  `compaction` entry, a multimodal user turn ending with `aborted`, a branched
  turn (`parentId` pointing back to an earlier entry) ending with `error`, a
  turn ending with `length`, and ignored/gap tail entries.
- `fork.jsonl`: forked v3 session with `parentSession`, `responseModel`, and
  `responseId`.
- `malformed.jsonl`: mismatched session header ID, a corrupt JSON line, an
  invalid base64 image, and an assistant message missing `stopReason`.
- `future.jsonl`: valid session followed by an undeclared `future_entry` record.
