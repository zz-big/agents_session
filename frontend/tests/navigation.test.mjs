import assert from 'node:assert/strict';
import { test } from 'node:test';
import { sessionKey, sessionRef } from '../src/domain/session.ts';
import { historyLocation } from '../src/domain/history.ts';
import { selectionOn } from '../src/app/useNavigation.ts';
import { highlight, plainSnippet } from '../src/features/search/search.ts';
import { folderName, relativeTime } from '../src/lib/format.ts';
import { toolDetail, toolLabel } from '../src/features/reader/conversation/tools.ts';
import { foldTurn } from '../src/features/reader/model/timeline.ts';

test('session identity keeps providers with the same native id apart', () => {
  assert.notEqual(sessionKey({ agent: 'codex', nativeId: 'same' }), sessionKey({ agent: 'claudecode', nativeId: 'same' }));
  assert.equal(sessionRef({ agent: 'codex', nativeId: 'abc' }), 'codex/abc');
  assert.equal(folderName('/work/team/project/'), 'project');
});

test('title positions remain absent while original zero sequences remain valid', () => {
  const session = { agent: 'example', nativeId: 'session' };
  assert.deepEqual(historyLocation(session, null, null).position, null);
  assert.deepEqual(historyLocation(session, 0, 0).position, { turnSeq: 0, itemSeq: 0 });
  assert.throws(() => historyLocation(session, null, 0), /incomplete/);
});

test('search highlighting is literal and case-insensitive', () => {
  const text = '<img onerror="run()"> [a.*] [A.*]';
  const parts = highlight(text, '[a.*]');
  assert.equal(parts.map(p => p.text).join(''), text);
  assert.equal(parts.filter(p => p.match).length, 2);
  assert.equal(highlight(text, '').length, 1);
  assert.equal(highlight(text, 'missing')[0].match, false);
});

test('search snippets drop Markdown markers but keep the words', () => {
  assert.equal(plainSnippet('## Title\n- **bold** and `code` [link](https://example.com)\n```go\nx := 1\n```'), 'Title bold and code link x := 1');
});

test('relative times count down to minutes and fall back to dates', () => {
  const now = Date.parse('2026-03-10T12:00:00Z');
  assert.equal(relativeTime(null, now), '');
  assert.match(relativeTime('2026-03-10T11:59:30Z', now), /\S/);
  assert.match(relativeTime('2026-03-10T11:30:00Z', now), /^30\D/);
  assert.match(relativeTime('2026-03-08T12:00:00Z', now), /^2\D/);
  assert.match(relativeTime('2026-01-02T12:00:00Z', now), /^1\/2$/);
  assert.throws(() => relativeTime('not a time', now), /invalid/);
});

test('tool rows show the tool and its main argument instead of raw JSON', () => {
  assert.equal(toolLabel('mcp__ccd_turn__update_plan'), 'update_plan');
  assert.equal(toolLabel('Bash'), 'Bash');
  assert.equal(toolDetail('{"command":"cat docs/README.md","description":"Show"}'), 'cat docs/README.md');
  assert.equal(toolDetail('{"command":"cat -n \\"a b\\" && ls ...'), 'cat -n "a b" && ls ...');
  assert.equal(toolDetail('{"file_path":"/work/a.go"}'), '/work/a.go');
  assert.equal(toolDetail('ls -la'), 'ls -la');
  assert.equal(toolDetail(null), '');
});

test('a turn folds everything except user input and its last reply', () => {
  const session = { agent: 'example', nativeId: 's' };
  const item = (seq, kind) => ({ session, turnSeq: 0, seq, kind, text: 'x' });
  const turn = { seq: 0, entries: [
    { type: 'item', item: item(0, 'user_message') },
    { type: 'item', item: item(1, 'assistant_message') },
    { type: 'tool', item: item(2, 'tool_call'), call: null, result: { status: 'unknown' } },
    { type: 'item', item: item(3, 'reasoning') },
    { type: 'item', item: item(5, 'assistant_message') },
  ] };
  const fold = foldTurn(turn);
  assert.equal(fold.reply, 5);
  assert.deepEqual([...fold.process], [1, 2, 3]);
  assert.deepEqual([fold.tools, fold.notes, fold.reasoning, fold.compactions], [1, 1, 1, 0]);
  const interrupted = foldTurn({ seq: 1, entries: [turn.entries[0], turn.entries[2]] });
  assert.equal(interrupted.reply, null);
  assert.deepEqual([...interrupted.process], [2]);
});

test('following the bottom survives content that renders after the first scroll', async () => {
  const { createFollow } = await import('../src/features/reader/model/follow.ts');
  const box = { scrollTop: 0, scrollHeight: 1000, clientHeight: 400, offsetOfTurn: () => null, firstVisibleTurn: () => ({ seq: 3, offset: -10 }) };
  const follow = createFollow({ kind: 'bottom' });
  assert.equal(follow.apply(box), true);
  assert.equal(box.scrollTop, 600);
  box.scrollHeight = 5000;
  follow.observe(box);
  assert.deepEqual(follow.target, { kind: 'bottom' });
  assert.equal(follow.apply(box), true);
  assert.equal(box.scrollTop, 4600);
});

test('a user scroll follows the first visible turn and keeps it in place when content changes above it', async () => {
  const { createFollow } = await import('../src/features/reader/model/follow.ts');
  let turnAt = 3000;
  const box = { scrollTop: 4600, scrollHeight: 5000, clientHeight: 400, offsetOfTurn: seq => seq === 12 ? turnAt : null, firstVisibleTurn: () => ({ seq: 12, offset: 150 }) };
  const follow = createFollow({ kind: 'bottom' });
  box.scrollTop = 2850;
  follow.observe(box);
  assert.deepEqual(follow.target, { kind: 'turn', seq: 12, offset: 150 });
  turnAt = 7000; box.scrollHeight = 9000;
  assert.equal(follow.apply(box), true);
  assert.equal(box.scrollTop, 6850);
  follow.observe(box);
  assert.deepEqual(follow.target, { kind: 'turn', seq: 12, offset: 150 });
});

test('a clamp at the bottom caused by shrinking content does not start following the bottom', async () => {
  const { createFollow } = await import('../src/features/reader/model/follow.ts');
  const box = { scrollTop: 3000, scrollHeight: 5000, clientHeight: 400, offsetOfTurn: () => null, firstVisibleTurn: () => ({ seq: 41, offset: -30 }) };
  const follow = createFollow(null);
  follow.observe(box);
  box.scrollHeight = 2400; box.scrollTop = 2000;
  follow.observe(box);
  assert.deepEqual(follow.target, { kind: 'turn', seq: 41, offset: -30 });
});

test('scrolling back to the bottom resumes following new content', async () => {
  const { createFollow } = await import('../src/features/reader/model/follow.ts');
  const box = { scrollTop: 1000, scrollHeight: 5000, clientHeight: 400, offsetOfTurn: () => 0, firstVisibleTurn: () => ({ seq: 1, offset: 0 }) };
  const follow = createFollow(null);
  follow.observe(box);
  assert.equal(follow.target.kind, 'turn');
  box.scrollTop = 4600;
  follow.observe(box);
  assert.deepEqual(follow.target, { kind: 'bottom' });
});

test('a session chosen on one machine is not shown, and so not read, once another machine is chosen', () => {
  const chosen = { machine: 'asx-studio', summary: { session: { agent: 'codex', nativeId: 'remote-only' } }, position: null };
  assert.equal(selectionOn(chosen, 'asx-studio'), chosen);
  assert.equal(selectionOn(chosen, ''), null);
  assert.equal(selectionOn(null, ''), null);
});
