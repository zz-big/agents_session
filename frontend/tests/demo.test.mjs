import assert from 'node:assert/strict';
import { test } from 'node:test';
import { demoSessions, loadDemoPage, searchDemo } from '../src/bridge/demo.ts';
import { createHistory, itemKinds } from '../src/features/sessions/history.ts';
import { buildTimeline } from '../src/features/sessions/timeline.ts';

test('fake boundary exercises multiple real history pages without leaking mutable fixtures', async () => {
  const history = createHistory(demoSessions[0].session, loadDemoPage);
  for (const kind of itemKinds) {
    do { await history.loadMore(kind); } while (history.getSnapshot().streams[kind].status !== 'complete');
  }
  const snapshot = history.getSnapshot();
  assert.equal(snapshot.items.filter(item => item.kind === 'user_message').length, 3);
  const timeline = buildTimeline(snapshot);
  assert.deepEqual(timeline.map(turn => turn.seq), [0, 1, 2]);
  assert(timeline.every(turn => turn.entries.find(entry => entry.type === 'tool')?.result.status === 'loaded'));
});

test('every fake search position addresses the corresponding original message', async () => {
  const hits = searchDemo('取消', 'all');
  assert(hits.length > 0);
  for (const hit of hits) {
    if (!hit.target.position) continue;
    const { turnSeq, itemSeq } = hit.target.position;
    const history = createHistory(hit.target.session, loadDemoPage);
    history.refresh(turnSeq);
    await history.loadMore('user_message');await history.loadMore('assistant_message');
    assert(history.getSnapshot().items.some(item => item.turnSeq === turnSeq && item.seq === itemSeq && item.text === hit.text));
    history.dispose();
  }
});

test('aborted fake reads reject explicitly and unknown sessions never return default data', async () => {
  const controller = new AbortController();controller.abort();
  const request = { session: demoSessions[0].session, fromTurn: 0, kind: 'user_message', cursor: '' };
  await assert.rejects(loadDemoPage(request, controller.signal), { name: 'AbortError' });
  await assert.rejects(loadDemoPage({ ...request, session: { agent: 'example', nativeId: 'missing' } }, new AbortController().signal), /not found/);
});
