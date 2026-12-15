# Grok Build fixtures

All records are handwritten with fake paths, prompts and IDs. No real transcript
text is included. The project directory `work-example` encodes `/work/example`.

- `main.jsonl`: five turns (completed, interrupted, error, unknown, open); a
  tool path and a working directory that locate the project; a prompt without
  `<user_query>`, timestamps in UTC+8, and context-only records (a bare
  timestamp, a tool catalog) before the fourth prompt that lend it their time.
- `child.jsonl`: a subagent transcript whose project comes from its parent.
- `malformed.jsonl`: one bad complete line, one real prompt and a partial suffix.
- `future.jsonl`: an unknown record type, unknown content blocks, an unknown
  end status, a missing one, a half-hour negative offset, and one record whose tool paths
  match the project name in two places, so the project stays unknown.
- `image.jsonl`: a prompt whose `<image_files>` lists an asset of its own
  project, an asset of another project under the legacy directory, an absent
  asset and an image outside any project, which stays a reference; the test
  writes the first two.

Tests place `main.jsonl` under the Grok Build directory and `child.jsonl` under
the legacy Cursor directory. The `migrated` case reuses `child.jsonl` as a
legacy copy of the main session, as a session that was never migrated, and as a
subagent with a longer top-level copy in both directories.
