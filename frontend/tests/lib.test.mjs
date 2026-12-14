import assert from 'node:assert/strict';
import { test } from 'node:test';
import { toError } from '../src/lib/errors.ts';
import { formatBytes, formatTokens } from '../src/lib/format.ts';
import { format, resolveLocale } from '../src/lib/i18n.ts';
import { checkNextCursor, mergeRows } from '../src/lib/pager.ts';

test('label formatting fills every placeholder and rejects a missing value', () => {
  assert.equal(format('{n} of {total}', { n: 2, total: 'all' }), '2 of all');
  assert.equal(format('{n} and {n}', { n: 0 }), '0 and 0');
  assert.throws(() => format('{agents} sessions', {}), /missing value for \{agents\}/);
});

test('non-Error causes become errors with their text and Errors pass through', () => {
  const original = new Error('kept');
  assert.equal(toError(original), original);
  assert.equal(toError('plain').message, 'plain');
});

test('a page that returns its own cursor as next is rejected and an empty next ends paging', () => {
  assert.throws(() => checkNextCursor('sessions', 'c1', 'c1'), /sessions: repeated cursor/);
  checkNextCursor('sessions', 'c1', '');
  checkNextCursor('sessions', '', 'c1');
});

test('merged pages keep first-seen order and let a later row replace the same key', () => {
  const rows = mergeRows([{ id: 'a', v: 1 }, { id: 'b', v: 1 }], [{ id: 'b', v: 2 }, { id: 'c', v: 1 }], row => row.id);
  assert.deepEqual(rows, [{ id: 'a', v: 1 }, { id: 'b', v: 2 }, { id: 'c', v: 1 }]);
});

test('byte and token counts use compact units', () => {
  assert.equal(formatBytes(512), '512 B');
  assert.equal(formatBytes(2048), '2.0 KB');
  assert.equal(formatBytes(3 * 1024 * 1024), '3.0 MB');
  assert.equal(formatTokens(999), '999');
  assert.equal(formatTokens(1500), '1.5k');
  assert.equal(formatTokens(2_500_000), '2.5M');
});

test('the system language picks Chinese only when the first preferred language is Chinese', () => {
  assert.equal(resolveLocale('system', ['zh-Hans-CN', 'en']), 'zh-CN');
  assert.equal(resolveLocale('system', ['en-US', 'zh-CN']), 'en');
  assert.equal(resolveLocale('system', []), 'en');
  assert.equal(resolveLocale('zh-CN', ['en-US']), 'zh-CN');
});
