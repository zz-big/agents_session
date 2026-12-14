import assert from 'node:assert/strict';
import { test } from 'node:test';
import { assistantMessage } from '../src/features/reader/conversation/assistant-message.ts';
const session = { agent: 'example', nativeId: 'history' };
const item = (turnSeq, seq, kind, text = 'text') => ({ session, turnSeq, seq, kind, text });

test('assistant-ui conversion preserves zero positions and separate adjacent replies', () => {
  const first = assistantMessage({ type: 'item', item: item(0, 0, 'assistant_message') });
  const adjacent = assistantMessage({ type: 'item', item: item(0, 1, 'assistant_message') });
  const nextTurn = assistantMessage({ type: 'item', item: item(1, 0, 'assistant_message') });
  assert.deepEqual(JSON.parse(first.id), ['example', 'history', 0, 0]);
  assert.equal(new Set([first.id, adjacent.id, nextTurn.id]).size, 3);
  assert.deepEqual(first.status, { type: 'complete', reason: 'unknown' });
  assert.equal(assistantMessage({ type: 'item', item: item(0, 2, 'user_message', '**literal**') }).content[0].text, '**literal**');
});

test('assistant-ui conversion distinguishes reasoning, missing text, empty text and unknown execution', () => {
  assert.equal(assistantMessage({ type: 'item', item: item(0, 0, 'reasoning') }).content[0].type, 'reasoning');
  assert.equal(assistantMessage({ type: 'item', item: item(0, 0, 'assistant_message', '') }).content[0].text, '');
  assert.notEqual(assistantMessage({ type: 'item', item: item(0, 0, 'assistant_message', null) }).content[0].text, '');
  const part = assistantMessage({ type: 'tool', item: item(0, 1, 'tool_call'), call: null, result: { status: 'unknown' } }).content[0];
  assert(!Object.hasOwn(part, 'result'));
  assert(!Object.hasOwn(part, 'isError'));
});

test('assistant-ui conversion uses only linked loaded results and explicit success', () => {
  const entry = { type: 'tool', item: item(0, 0, 'tool_call'), call: { session, turnSeq: 0, itemSeq: 0, name: 'read', argSummary: 'stored summary', resultItemSeq: 2, ok: null } };
  for (const status of ['not-loaded', 'missing']) {
    const part = assistantMessage({ ...entry, result: { status, itemSeq: 2 } }).content[0];
    assert(!Object.hasOwn(part, 'result'));
    assert(!Object.hasOwn(part, 'isError'));
  }
  const loaded = assistantMessage({ ...entry, call: { ...entry.call, ok: false }, result: { status: 'loaded', item: item(0, 2, 'tool_result', null) } }).content[0];
  assert.equal(loaded.result, null);
  assert.equal(loaded.isError, true);
  assert.equal(loaded.argsText, 'stored summary');
});
