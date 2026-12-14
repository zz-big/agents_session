import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createHistory } from '../src/features/reader/model/history.ts';
import { buildTimeline } from '../src/features/reader/model/timeline.ts';

const session = { agent: 'example', nativeId: 'session-main' };
const item = (seq, kind = 'assistant_message', text = 'body', turnSeq = 0) => ({ session, turnSeq, seq, kind, text });
const call = (itemSeq, resultItemSeq = null, turnSeq = 0, ok = null) => ({ turnSeq, itemSeq, call: { name: 'Read', argSummary: null, resultItemSeq, ok } });
const ref = (itemSeq, index = 0, turnSeq = 0) => ({ session, turnSeq, itemSeq, index, kind: 'image', name: null, mediaType: 'image/png', bytes: 1, stored: true, path: null, openable: false });
const at = (turnSeq, itemSeq) => v => v.turnSeq === turnSeq && v.itemSeq === itemSeq;
function page(items = [], next = '', calls = [], attachments = []) {
  for (const v of items) {
    if (!('call' in v)) v.call = calls.find(at(v.turnSeq, v.seq))?.call ?? null;
    if (!('attachments' in v)) v.attachments = attachments.filter(at(v.turnSeq, v.seq));
  }
  return { items, next };
}
function deferred() {
  let resolve, reject;
  const promise = new Promise((yes, no) => { resolve = yes; reject = no; });
  return { promise, resolve, reject };
}
function queued(...responses) {
  const requests = [];
  const load = async (request, signal) => {
    requests.push({ ...request, signal });
    const response = responses.shift();
    if (response === undefined) throw new Error('unexpected page read');
    if (response instanceof Error) throw response;
    return await response;
  };
  return { load, requests };
}

test('zero-based positions, null text and identical text keep distinct identities', async () => {
  const source = queued(page([item(2), item(0, 'assistant_message', null), item(1)]));
  const history = createHistory(session, source.load);
  await history.loadMore('assistant_message');
  assert.deepEqual(history.getSnapshot().items.map(v => [v.turnSeq, v.seq, v.text]), [[0, 0, null], [0, 1, 'body'], [0, 2, 'body']]);
  assert.equal(source.requests[0].anchor, 0);
});

test('each kind owns its cursor and completion; complete streams do not read again', async () => {
  const source = queued(page([item(0)], 'messages-next'), page([item(1, 'reasoning')], 'reasoning-next'), page([item(2, 'reasoning')]), page([item(3)]));
  const history = createHistory(session, source.load);
  await history.loadMore('assistant_message');
  await history.loadMore('reasoning');
  await history.loadMore('reasoning');
  await history.loadMore('reasoning');
  await history.loadMore('assistant_message');
  assert.deepEqual(source.requests.map(r => [r.kind, r.cursor]), [['assistant_message', ''], ['reasoning', ''], ['reasoning', 'reasoning-next'], ['assistant_message', 'messages-next']]);
  const snapshot = history.getSnapshot();
  assert.equal(snapshot.newer.reasoning.status, 'complete');
  assert.equal(snapshot.newer.tool_result.status, 'unloaded');
});

test('overlapping identities are replaced as complete records without text deduplication', async () => {
  const source = queued(page([item(0, 'tool_call')], 'next', [call(0, 2, 0, true)]), page([item(0, 'tool_call', 'updated')], '', [call(0)]));
  const history = createHistory(session, source.load);
  await history.loadMore('tool_call');
  await history.loadMore('tool_call');
  assert.equal(history.getSnapshot().items.length, 1);
  assert.equal(history.getSnapshot().items[0].text, 'updated');
  assert.equal(history.getSnapshot().items[0].call.resultItemSeq, null);
  assert.equal(history.getSnapshot().items[0].call.ok, null);
});

test('load failure retains content and retries the failed cursor', async () => {
  const failure = new Error('reader unavailable');
  const source = queued(page([item(0)], 'next'), failure, page([item(1)]));
  const history = createHistory(session, source.load);
  await history.loadMore('assistant_message');
  await assert.rejects(history.loadMore('assistant_message'), { cause: failure });
  const state = history.getSnapshot();
  assert.equal(state.items.length, 1);
  assert.equal(state.newer.assistant_message.status, 'error');
  assert.equal(state.newer.assistant_message.cursor, 'next');
  await history.loadMore('assistant_message');
  assert.deepEqual(source.requests.map(r => r.cursor), ['', 'next', 'next']);
  assert.equal(history.getSnapshot().items.length, 2);
});

test('concurrent loads of the same stream share one request', async () => {
  const pending = deferred();
  const source = queued(pending.promise);
  const history = createHistory(session, source.load);
  const first = history.loadMore('assistant_message'), second = history.loadMore('assistant_message');
  assert.equal(first, second);
  assert.equal(source.requests.length, 1);
  pending.resolve(page([item(0)]));
  await first;
});

for (const outcome of ['success', 'failure']) {
  test(`refresh aborts old requests and ignores late ${outcome}`, async () => {
    const pending = deferred();
    const source = queued(pending.promise, page([item(0, 'assistant_message', 'current', 7)]));
    const history = createHistory(session, source.load);
    const old = history.loadMore('assistant_message');
    history.refresh(7);
    assert.equal(source.requests[0].signal.aborted, true);
    await history.loadMore('assistant_message');
    if (outcome === 'success') pending.resolve(page([item(0, 'assistant_message', 'stale')]));
    else pending.reject(new Error('stale error'));
    await old;
    assert.equal(history.getSnapshot().items[0].text, 'current');
    assert.equal(history.getSnapshot().newer.assistant_message.status, 'complete');
    assert.equal(source.requests[1].anchor, 7);
  });
}

test('disposed readers abort in-flight work, release records and reject new loads', async () => {
  const pending = deferred(), source = queued(pending.promise);
  const history = createHistory(session, source.load);
  const loading = history.loadMore('reasoning');
  history.dispose();
  pending.resolve(page([item(0, 'reasoning')]));
  await loading;
  assert.equal(source.requests[0].signal.aborted, true);
  assert.deepEqual(history.getSnapshot(), { status: 'disposed' });
  assert.throws(() => history.loadMore('reasoning'), /disposed/);
  assert.throws(() => history.refresh(), /disposed/);
});

test('malformed pages do not partially commit records or advance the cursor', async () => {
  const source = queued(page([item(0)], 'next'), page([item(1), { ...item(2), session: { agent: 'example', nativeId: 'other' } }]), page([item(1)]));
  const history = createHistory(session, source.load);
  await history.loadMore('assistant_message');
  await assert.rejects(history.loadMore('assistant_message'), /session/);
  assert.deepEqual(history.getSnapshot().items.map(v => v.seq), [0]);
  await history.loadMore('assistant_message');
  assert.equal(source.requests[2].cursor, 'next');
});

test('cursor loops fail with context while preserving the last successful page', async () => {
  const source = queued(page([item(0)], 'a'), page([item(1)], 'b'), page([item(2)], 'a'));
  const history = createHistory(session, source.load);
  await history.loadMore('assistant_message');
  await history.loadMore('assistant_message');
  await assert.rejects(history.loadMore('assistant_message'), /cursor/);
  assert.deepEqual(history.getSnapshot().items.map(v => v.seq), [0, 1]);
  assert.equal(history.getSnapshot().newer.assistant_message.cursor, 'b');
});

test('reader copies boundary records and exposes immutable snapshots', async () => {
  const incoming = item(0), source = queued(page([incoming]));
  const key = { ...session }, history = createHistory(key, source.load);
  key.nativeId = 'mutated';
  await history.loadMore('assistant_message');
  incoming.text = 'mutated';
  const snapshot = history.getSnapshot();
  assert.equal(snapshot.items[0].text, 'body');
  assert.equal(snapshot.session.nativeId, 'session-main');
  assert.throws(() => snapshot.items.push(item(1)), TypeError);
  assert.throws(() => { snapshot.items[0].text = 'outside'; }, TypeError);
});

test('pages of another kind or with foreign metadata fail before committing', async () => {
  const invalidPages = [
    [page([item(0, 'reasoning')]), 'assistant_message'],
    [page([item(0)], '', [call(0)]), 'assistant_message'],
    [page([item(0, 'user_message')], '', [], [{ ...ref(0), session: { agent: 'other', nativeId: 'session-main' } }]), 'user_message'],
    [page([{ ...item(0, 'user_message'), attachments: [ref(1)] }]), 'user_message'],
  ];
  for (const [response, kind] of invalidPages) {
    const source = queued(response), history = createHistory(session, source.load);
    await assert.rejects(history.loadMore(kind));
    assert.equal(history.getSnapshot().items.length, 0);
  }
  const history = createHistory(session, queued().load);
  assert.throws(() => history.loadMore('unknown'), /kind/);
  assert.throws(() => history.refresh(-1), /position/);
});

test('tool results use explicit same-turn links, including reverse completion order', async () => {
  const source = queued(
    page([item(0, 'tool_call'), item(1, 'tool_call')], '', [call(0, 4), call(1, 3, 0, false)]),
    page([item(4, 'tool_result', 'first'), item(3, 'tool_result', 'second')]),
  );
  const history = createHistory(session, source.load);
  await history.loadMore('tool_call');
  let timeline = buildTimeline(history.getSnapshot());
  assert.equal(timeline[0].entries[0].result.status, 'not-loaded');
  await history.loadMore('tool_result');
  timeline = buildTimeline(history.getSnapshot());
  assert.deepEqual(timeline[0].entries.map(v => [v.item.seq, v.result.item.text, v.call.ok]), [[0, 'first', null], [1, 'second', false]]);
});

test('unmatched results survive; incomplete call coverage does not claim no association', async () => {
  const source = queued(page([item(2, 'tool_result', 'orphan')]), page([item(0, 'tool_call')], '', [call(0)]));
  const history = createHistory(session, source.load);
  await history.loadMore('tool_result');
  let entries = buildTimeline(history.getSnapshot())[0].entries;
  assert.equal(entries[0].relation, 'unresolved');
  await history.loadMore('tool_call');
  entries = buildTimeline(history.getSnapshot())[0].entries;
  assert.equal(entries[0].result.status, 'unknown');
  assert.equal(entries[1].relation, 'unlinked');
});

test('equal item numbers in different turns never cross-link; absent complete results stay missing', async () => {
  const source = queued(page([item(0, 'tool_call')], '', [call(0, 2)]), page([item(2, 'tool_result', 'other turn', 1)]));
  const history = createHistory(session, source.load);
  await history.loadMore('tool_call');
  await history.loadMore('tool_result');
  const timeline = buildTimeline(history.getSnapshot());
  assert.equal(timeline[0].entries[0].result.status, 'missing');
  assert.equal(timeline[1].entries[0].item.text, 'other turn');
});

test('refresh invalidates every stream, tool link and previously complete coverage', async () => {
  const source = queued(page([item(0, 'tool_call')], '', [call(0, 2)]), page([item(2, 'tool_result')]));
  const history = createHistory(session, source.load);
  await history.loadMore('tool_call');await history.loadMore('tool_result');
  history.refresh(3);
  assert.equal(history.getSnapshot().items.length, 0);
  assert([...Object.values(history.getSnapshot().newer), ...Object.values(history.getSnapshot().older)].every(s => s.status === 'unloaded'));
});

test('synchronously thrown boundary errors release the request slot for retry', async () => {
  let count = 0;
  const history = createHistory(session, () => { if (++count === 1) throw new Error('sync failure'); return Promise.resolve(page([item(0)])); });
  await assert.rejects(history.loadMore('assistant_message'), /sync failure/);
  await history.loadMore('assistant_message');
  assert.equal(count, 2);
  assert.equal(history.getSnapshot().newer.assistant_message.status, 'complete');
});

test('replacement without tool metadata removes a stale association', async () => {
  const source = queued(page([item(0, 'tool_call')], 'next', [call(0, 2)]), page([item(0, 'tool_call')]));
  const history = createHistory(session, source.load);
  await history.loadMore('tool_call');await history.loadMore('tool_call');
  assert.equal(history.getSnapshot().items[0].call, null);
  assert.equal(buildTimeline(history.getSnapshot())[0].entries[0].result.status, 'unknown');
});

test('attachments travel with their item; a linked result brings its attachments to the call', async () => {
  const source = queued(
    page([item(0, 'tool_call')], '', [call(0, 2)], [ref(0, 1), ref(0, 0)]),
    page([item(2, 'tool_result')], '', [], [ref(2)]),
  );
  const history = createHistory(session, source.load);
  await history.loadMore('tool_call');
  assert.deepEqual(history.getSnapshot().items[0].attachments.map(v => v.index), [0, 1]);
  await history.loadMore('tool_result');
  const entry = buildTimeline(history.getSnapshot())[0].entries[0];
  assert.deepEqual(entry.attachments.map(v => [v.itemSeq, v.index]), [[0, 0], [0, 1], [2, 0]]);
});

test('superseded request completion cannot release a newer in-flight request', async () => {
  const old = deferred(), current = deferred(), source = queued(old.promise, current.promise);
  const history = createHistory(session, source.load);
  const first = history.loadMore('assistant_message');
  history.refresh();
  const second = history.loadMore('assistant_message');
  old.reject(new Error('superseded'));await first;
  assert.equal(history.getSnapshot().newer.assistant_message.status, 'loading');
  assert.equal(history.loadMore('assistant_message'), second);
  assert.equal(source.requests.length, 2);
  current.resolve(page([item(0)]));await second;
});

test('reading projection exposes individually requested result failures with full process hidden', async () => {
  const { projectReading } = await import('../src/features/reader/model/timeline.ts');
  const source = queued(page(), page(), page(), page(), new Error('tool result unavailable'));
  const history = createHistory(session, source.load);
  for (const kind of ['user_message', 'assistant_message', 'tool_call', 'compaction']) await history.loadMore(kind);
  await assert.rejects(history.loadMore('tool_result'));
  const view = projectReading(history.getSnapshot(), false);
  assert.equal(view.errors.length, 1);
  assert.equal(view.errors[0].kind, 'tool_result');
  assert.equal(view.empty, false);
});

test('hidden reasoning does not leave phantom turn anchors or hide the empty view', async () => {
  const { projectReading } = await import('../src/features/reader/model/timeline.ts');
  const source = queued(page(), page(), page(), page(), page([item(0, 'reasoning', null)]));
  const history = createHistory(session, source.load);
  for (const kind of ['user_message', 'assistant_message', 'tool_call', 'compaction', 'reasoning']) await history.loadMore(kind);
  assert.equal(projectReading(history.getSnapshot(), true).turns.length, 1);
  const hidden = projectReading(history.getSnapshot(), false);
  assert.equal(hidden.turns.length, 0);
  assert.equal(hidden.empty, true);
});

test('turns appear only once every conversation stream has read past them', async () => {
  const { projectReading } = await import('../src/features/reader/model/timeline.ts');
  const source = queued(
    page([item(0, 'user_message', 'a', 0), item(0, 'user_message', 'b', 1), item(0, 'user_message', 'c', 2)]),
    page([item(1, 'assistant_message', 'reply a', 0), item(1, 'assistant_message', 'reply b', 1)], 'assistant-next'),
    page(), page(),
    page([item(1, 'assistant_message', 'reply c', 2)]));
  const history = createHistory(session, source.load);
  for (const kind of ['user_message', 'assistant_message', 'tool_call', 'compaction']) await history.loadMore(kind);
  const partial = projectReading(history.getSnapshot(), false);
  assert.deepEqual(partial.turns.map(turn => turn.seq), [0]);
  assert.equal(partial.hasNewer, true);
  assert.equal(partial.empty, false);
  await history.loadMore('assistant_message');
  assert.deepEqual(projectReading(history.getSnapshot(), false).turns.map(turn => turn.seq), [0, 1, 2]);
});

test('reading from the end loads older pages and shows turns only above the oldest partly read one', async () => {
  const { projectReading } = await import('../src/features/reader/model/timeline.ts');
  const source = queued(
    page([item(0, 'user_message', 'b', 1), item(0, 'user_message', 'c', 2)], 'users-older'),
    page([item(1, 'assistant_message', 'reply c', 2)], 'replies-older'),
    page(), page(),
    page([item(1, 'assistant_message', 'reply a', 0), item(1, 'assistant_message', 'reply b', 1)]),
    page([item(0, 'user_message', 'a', 0)]));
  const history = createHistory(session, source.load);
  history.refresh(null);
  assert(Object.values(history.getSnapshot().newer).every(s => s.status === 'complete'));
  for (const kind of ['user_message', 'assistant_message', 'tool_call', 'compaction']) await history.loadMore(kind, 'older');
  assert.deepEqual(source.requests.map(r => [r.direction, r.anchor]).slice(0, 1), [['older', null]]);
  let view = projectReading(history.getSnapshot(), false);
  assert.deepEqual(view.turns.map(turn => turn.seq), []);
  assert.equal(view.hasOlder, true);
  assert.equal(view.hasNewer, false);
  assert.deepEqual(view.older, ['assistant_message']);
  await history.loadMore('assistant_message', 'older');
  view = projectReading(history.getSnapshot(), false);
  assert.deepEqual(view.turns.map(turn => turn.seq), [2]);
  assert.deepEqual(view.older, ['user_message']);
  await history.loadMore('user_message', 'older');
  view = projectReading(history.getSnapshot(), false);
  assert.deepEqual(view.turns.map(turn => turn.seq), [0, 1, 2]);
  assert.equal(view.hasOlder, false);
});

test('an anchored reader shows the anchor turn onward and reads older turns before it', async () => {
  const { projectReading } = await import('../src/features/reader/model/timeline.ts');
  const source = queued(
    page([item(0, 'user_message', 'd', 3)]), page([item(1, 'assistant_message', 'reply d', 3)]), page(), page(),
    page([item(0, 'user_message', 'c', 2)]), page([item(1, 'assistant_message', 'reply c', 2)], 'more'), page(), page());
  const history = createHistory(session, source.load);
  history.refresh(3);
  for (const kind of ['user_message', 'assistant_message', 'tool_call', 'compaction']) await history.loadMore(kind);
  let view = projectReading(history.getSnapshot(), false);
  assert.deepEqual(view.turns.map(turn => turn.seq), [3]);
  assert.deepEqual(view.older, ['user_message', 'assistant_message', 'tool_call', 'compaction']);
  for (const kind of view.older) await history.loadMore(kind, 'older');
  assert.deepEqual(source.requests.slice(4).map(r => [r.direction, r.anchor]), [['older', 3], ['older', 3], ['older', 3], ['older', 3]]);
  view = projectReading(history.getSnapshot(), false);
  assert.deepEqual(view.turns.map(turn => turn.seq), [3]);
  assert.deepEqual(view.older, ['assistant_message']);
});

test('older pages may not return the anchor turn or later', async () => {
  const history = createHistory(session, queued(page([item(0, 'user_message', 'x', 3)])).load);
  history.refresh(3);
  await assert.rejects(history.loadMore('user_message', 'older'), /follows requested position/);
  assert.equal(history.getSnapshot().items.length, 0);
  assert.throws(() => history.loadMore('user_message', 'sideways'), /direction/);
});
