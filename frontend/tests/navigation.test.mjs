import assert from 'node:assert/strict';
import { test } from 'node:test';
import { sessionIdentity, sessionRef } from '../src/features/sessions/browser.ts';
import { highlight, plainSnippet, searchTarget } from '../src/features/search/search.ts';
import { relativeTime } from '../src/features/sessions/time.ts';
import { toolDetail, toolLabel } from '../src/features/sessions/tools.ts';
import { foldTurn } from '../src/features/sessions/timeline.ts';
import { folderName } from '../src/features/projects/projects.ts';

test('session identity keeps providers with the same native id apart', () => {
  assert.notEqual(sessionIdentity({ agent: 'codex', nativeId: 'same' }), sessionIdentity({ agent: 'claudecode', nativeId: 'same' }));
  assert.equal(sessionRef({ agent: 'codex', nativeId: 'abc' }), 'codex/abc');
  assert.equal(folderName('/work/team/project/'), 'project');
});

test('title positions remain absent while original zero sequences remain valid', () => {
  const session = { agent: 'example', nativeId: 'session' };
  assert.deepEqual(searchTarget(session, null, null).position, null);
  assert.deepEqual(searchTarget(session, 0, 0).position, { turnSeq: 0, itemSeq: 0 });
  assert.throws(() => searchTarget(session, null, 0), /incomplete/);
  assert.throws(() => searchTarget(session, 0, Number.MAX_SAFE_INTEGER + 1), /position/);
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

test('the outline reads every turn prompt across pages, once per turn', async () => {
  const { readOutline } = await import('../src/features/sessions/outline.ts');
  const session = { agent: 'example', nativeId: 's' };
  const user = (turnSeq, seq, text) => ({ session, turnSeq, seq, kind: 'user_message', text });
  const pages = [
    { items: [user(0, 0, 'first\n  prompt'), user(0, 3, 'queued in same turn')], toolCalls: [], attachments: [], next: 'p2' },
    { items: [user(1, 0, 'x'.repeat(200)), user(2, 0, null)], toolCalls: [], attachments: [], next: '' },
  ];
  const requests = [], seen = [];
  await readOutline(session, async request => { requests.push(request); return pages.shift(); }, new AbortController().signal, turns => seen.push(turns));
  assert.deepEqual(requests.map(r => [r.kind, r.fromTurn, r.cursor]), [['user_message', 0, ''], ['user_message', 0, 'p2']]);
  const last = seen.at(-1);
  assert.deepEqual(last.map(t => t.seq), [0, 1, 2]);
  assert.equal(last[0].prompt, 'first prompt');
  assert.equal(last[1].prompt.length, 80);
  assert.equal(seen.length, 2);
});

test('the outline rejects a repeated cursor instead of looping', async () => {
  const { readOutline } = await import('../src/features/sessions/outline.ts');
  const session = { agent: 'example', nativeId: 's' };
  await assert.rejects(readOutline(session, async () => ({ items: [], toolCalls: [], attachments: [], next: 'same' }), new AbortController().signal, () => {}), /repeated cursor/);
});

test('following the bottom survives content that renders after the first scroll', async () => {
  const { createFollow } = await import('../src/features/sessions/follow.ts');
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
  const { createFollow } = await import('../src/features/sessions/follow.ts');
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
  const { createFollow } = await import('../src/features/sessions/follow.ts');
  const box = { scrollTop: 3000, scrollHeight: 5000, clientHeight: 400, offsetOfTurn: () => null, firstVisibleTurn: () => ({ seq: 41, offset: -30 }) };
  const follow = createFollow(null);
  follow.observe(box);
  box.scrollHeight = 2400; box.scrollTop = 2000;
  follow.observe(box);
  assert.deepEqual(follow.target, { kind: 'turn', seq: 41, offset: -30 });
});

test('scrolling back to the bottom resumes following new content', async () => {
  const { createFollow } = await import('../src/features/sessions/follow.ts');
  const box = { scrollTop: 1000, scrollHeight: 5000, clientHeight: 400, offsetOfTurn: () => 0, firstVisibleTurn: () => ({ seq: 1, offset: 0 }) };
  const follow = createFollow(null);
  follow.observe(box);
  assert.equal(follow.target.kind, 'turn');
  box.scrollTop = 4600;
  follow.observe(box);
  assert.deepEqual(follow.target, { kind: 'bottom' });
});
