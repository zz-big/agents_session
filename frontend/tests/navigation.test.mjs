import assert from 'node:assert/strict';
import { test } from 'node:test';
import { groupSessions, sessionIdentity } from '../src/features/sessions/browser.ts';
import { highlight, searchTarget } from '../src/features/search/search.ts';

test('exact directories preserve mixed providers and distinguish child paths and unknown cwd', () => {
  const make = (agent, cwd) => ({ session: { agent, nativeId: 'same-id' }, provider: agent, cwd, title: null });
  const rows = [make('codex', '/work/a'), make('claudecode', '/work/a'), make('codex', '/work/a/child'), make('codex', null)];
  const grouped = groupSessions(rows);
  assert.equal(grouped.length, 3);
  assert.equal(grouped[0].sessions.length, 2);
  assert.notEqual(sessionIdentity(rows[0].session), sessionIdentity(rows[1].session));
  assert(Object.isFrozen(grouped[0].sessions));
});

test('title positions remain absent while original zero sequences remain valid', () => {
  const session = { agent: 'example', nativeId: 'session' };
  assert.deepEqual(searchTarget(session, null, null).position, null);
  assert.deepEqual(searchTarget(session, 0, 0).position, { turnSeq: 0, itemSeq: 0 });
  assert.throws(() => searchTarget(session, null, 0), /incomplete/);
  assert.throws(() => searchTarget(session, 0, Number.MAX_SAFE_INTEGER + 1), /position/);
});

test('search highlighting retains literal hostile text and does not interpret regular expressions', () => {
  const text = '<img onerror="run()"> [a.*] [a.*]';
  const parts = highlight(text, '[a.*]');
  assert.equal(parts.map(p => p.text).join(''), text);
  assert.equal(parts.filter(p => p.match).length, 2);
  assert.equal(highlight(text, '').length, 1);
  assert.equal(highlight(text, 'missing')[0].match, false);
});
