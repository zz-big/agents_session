#!/bin/sh
set -eu

root=$(cd "$(dirname "$0")/.." && pwd)
asx="$root/bin/asx"
codex="$root/internal/provider/codex/testdata"
claude="$root/internal/provider/claudecode/testdata"
pi="$root/internal/provider/pi/testdata"

work=$(mktemp -d "${TMPDIR:-/tmp}/asx-stack-test.XXXXXX")
watcher=""
cleanup() {
	if [ -n "$watcher" ]; then kill "$watcher" 2>/dev/null || true; fi
	rm -rf "$work"
}
trap cleanup EXIT

export ASX_AGENT_HOME="$work/home" ASX_DATA_DIR="$work/data"
fail() { echo "stack-test: $1"; exit 1; }

day="$ASX_AGENT_HOME/.codex/sessions/2026/01/01"
project="$ASX_AGENT_HOME/.claude/projects/example"
pisessions="$ASX_AGENT_HOME/.pi/agent/sessions/--Users-me-team-project--"
mkdir -p "$day" "$project/session-main/subagents" "$pisessions"
for f in recent old subagent header diverge; do cp "$codex/$f.jsonl" "$day/rollout-$f.jsonl"; done
cp "$codex/session_index.jsonl" "$ASX_AGENT_HOME/.codex/session_index.jsonl"
cp "$claude/main.jsonl" "$project/session-main.jsonl"
cp "$claude/child.jsonl" "$project/session-main/subagents/agent-worker.jsonl"
cp "$claude/queued.jsonl" "$project/session-queued.jsonl"
cp "$pi/main.jsonl" "$pisessions/2026-01-01T00-00-00-000Z_session-main.jsonl"
cp "$pi/fork.jsonl" "$pisessions/2026-01-01T01-00-00-000Z_session-fork.jsonl"

"$asx" --version | grep -Eq '^asx [0-9]' || fail "the build carries no version"

"$asx" projects add /
"$asx" capture
out=$("$asx" status)
echo "$out"
echo "$out" | grep -q 'with_errors=0' || fail "source errors"
if echo "$out" | grep -q 'sessions=0 '; then fail "nothing captured"; fi

"$asx" search Explain | grep -q 'user_input' || fail "prompt search failed"
"$asx" search 'Final name' | grep -q 'title' || fail "title search failed"
"$asx" search 'Claude final name' | grep -q 'claudecode/session-main' || fail "Claude title search failed"
"$asx" search 'Inspect the helper' | grep -q 'claudecode/session-main/agent-worker' || fail "Claude child search failed"
"$asx" search 'First queued prompt' | grep -q 'claudecode/session-queued' || fail "queued prompt search failed"
"$asx" search 'Pi final name' | grep -q 'pi/session-main' || fail "Pi title search failed"
"$asx" search 'Follow up on the fork' | grep -q 'pi/session-fork' || fail "Pi fork search failed"

"$asx" capture --watch >/dev/null 2>&1 &
watcher=$!
sleep 1
if "$asx" capture >/dev/null 2>&1; then fail "second writer was not refused"; fi
kill -INT "$watcher"
wait "$watcher" || fail "watch did not stop cleanly"
watcher=""
echo "stack-test: ok"
