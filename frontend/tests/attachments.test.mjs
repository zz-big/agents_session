import test from 'node:test';
import assert from 'node:assert/strict';
import { createContentCache } from '../src/features/reader/conversation/attachments.ts';

const session = { agent: 'codex', nativeId: 'session-a' };
const key = index => ({ session, turnSeq: 0, itemSeq: 0, index });

test('the content cache loads each attachment once, retries after failure and revokes URLs on dispose', async () => {
  const calls = [], revoked = [];
  const revoke = URL.revokeObjectURL;
  URL.revokeObjectURL = url => { revoked.push(url); revoke(url); };
  try {
    let fail = true;
    const cache = createContentCache(async k => {
      calls.push(k.index);
      if (k.index === 1 && fail) { fail = false; throw new Error('bridge down'); }
      return { fileName: 'a.png', mediaType: 'image/png', data: new Uint8Array([1, 2]) };
    });
    const [a, b] = await Promise.all([cache.get(key(0)), cache.get(key(0))]);
    assert.equal(a, b);
    assert.deepEqual(calls, [0]);
    await assert.rejects(cache.get(key(1)), /bridge down/);
    const retried = await cache.get(key(1));
    assert.deepEqual(calls, [0, 1, 1]);
    cache.dispose();
    assert.deepEqual(revoked.sort(), [a.url, retried.url].sort());
    await assert.rejects(cache.get(key(0)), /disposed/);
  } finally {
    URL.revokeObjectURL = revoke;
  }
});
