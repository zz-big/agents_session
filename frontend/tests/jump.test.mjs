import assert from 'node:assert/strict';
import { test } from 'node:test';
import { edgeDistance, edgeToLoad, holdTimeline } from '../src/features/reader/model/jump.ts';

const turns = (...seqs) => seqs.map(seq => ({ seq, entries: [] }));

test('without a pending jump the loaded turns are shown as they are', () => {
  const loaded = { anchor: 3, turns: turns(3, 4) };
  assert.deepEqual(holdTimeline(null, loaded, 9, null), { waiting: false, timeline: loaded.turns });
});

test('a jump keeps the previous timeline until the new anchor is loaded', () => {
  const held = turns(0, 1);
  const result = holdTimeline(held, { anchor: 0, turns: turns(0, 1, 2) }, 5, { kind: 'turn', seq: 5, offset: 24 });
  assert.equal(result.waiting, true);
  assert.equal(result.timeline, held);
});

test('a jump keeps the previous timeline while the anchored history lacks the followed turn', () => {
  const held = turns(0, 1);
  const result = holdTimeline(held, { anchor: 5, turns: turns(6) }, 5, { kind: 'turn', seq: 5, offset: 24 });
  assert.equal(result.waiting, true);
  assert.equal(result.timeline, held);
});

test('a jump releases the held timeline once the anchored history contains the followed turn', () => {
  const loaded = { anchor: 5, turns: turns(5, 6) };
  assert.deepEqual(holdTimeline(turns(0, 1), loaded, 5, { kind: 'turn', seq: 5, offset: 24 }), { waiting: false, timeline: loaded.turns });
});

test('without a followed turn the hold waits for the first held turn', () => {
  const held = turns(1, 2);
  assert.equal(holdTimeline(held, { anchor: 5, turns: turns(5, 6) }, 5, { kind: 'bottom' }).waiting, true);
  assert.equal(holdTimeline(held, { anchor: 5, turns: turns(1, 5) }, 5, null).waiting, false);
  assert.equal(holdTimeline([], { anchor: 5, turns: turns(5) }, 5, null).waiting, true);
});

const edge = overrides => ({ busy: false, hasOlder: true, hasNewer: true, waiting: false, followingBottom: false, above: edgeDistance, below: edgeDistance, ...overrides });

test('edge loading waits while a page is loading or a stream failed', () => {
  assert.equal(edgeToLoad(edge({ busy: true, below: 0, above: 0 })), null);
});

test('edge loading prefers newer pages near the bottom, while following it, or while a jump waits', () => {
  assert.equal(edgeToLoad(edge({ below: edgeDistance - 1, above: 0 })), 'newer');
  assert.equal(edgeToLoad(edge({ followingBottom: true })), 'newer');
  assert.equal(edgeToLoad(edge({ waiting: true })), 'newer');
  assert.equal(edgeToLoad(edge({ hasNewer: false, waiting: true, above: 0 })), null);
});

test('edge loading reads older pages only near the top and not while a jump waits', () => {
  assert.equal(edgeToLoad(edge({ above: edgeDistance - 1 })), 'older');
  assert.equal(edgeToLoad(edge({ above: edgeDistance })), null);
  assert.equal(edgeToLoad(edge({ hasNewer: false, hasOlder: false, above: 0 })), null);
});
