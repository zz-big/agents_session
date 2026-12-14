import assert from 'node:assert/strict';
import { test } from 'node:test';
import { collapsedRows, sessionRows } from '../src/features/projects/session-rows.ts';

test('collapsed session rows show the most recent ones, keep the chosen session visible, and offer to expand', () => {
  const sessions = Array.from({ length: 12 }, (_, i) => i);
  const collapsed = sessionRows(sessions, '', false, row => row === 10);
  assert.deepEqual(collapsed.rows, [...sessions.slice(0, collapsedRows), 10]);
  assert.equal(collapsed.more, 'expand');
  assert.equal(collapsed.collapse, false);
  assert.equal(sessionRows(sessions.slice(0, 3), '', false, () => false).more, null);
  assert.equal(sessionRows(sessions.slice(0, 3), 'c1', false, () => false).more, 'expand');
});

test('expanded session rows show every loaded row, load the next page only when one exists, and offer to collapse', () => {
  const sessions = Array.from({ length: 12 }, (_, i) => i);
  assert.deepEqual(sessionRows(sessions, 'c1', true, () => false), { rows: sessions, more: 'loadMore', collapse: true });
  assert.equal(sessionRows(sessions, '', true, () => false).more, null);
});
