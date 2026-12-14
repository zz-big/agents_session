import assert from 'node:assert/strict';
import { test } from 'node:test';
import { applyTheme, readTheme } from '../src/app/preferences.ts';

function storage(initial) {
  const values = new Map(Object.entries(initial));
  return { values, getItem: key => values.get(key) ?? null, setItem: (key, value) => { values.set(key, value); }, removeItem: key => { values.delete(key); } };
}

test('a saved theme is read back and an absent one follows the system', () => {
  assert.equal(readTheme(storage({ 'asx.theme': 'light' })), 'light');
  assert.equal(readTheme(storage({})), 'system');
});

test('an unknown saved theme is discarded and the system theme is used', () => {
  const store = storage({ 'asx.theme': 'sepia' });
  assert.equal(readTheme(store), 'system');
  assert.equal(store.values.has('asx.theme'), false);
});

test('the chosen theme sets the root color scheme and a system theme follows both', () => {
  const root = { style: {}, dataset: {} };
  applyTheme(root, 'dark');
  assert.deepEqual([root.style.colorScheme, root.dataset.theme], ['dark', 'dark']);
  applyTheme(root, 'system');
  assert.deepEqual([root.style.colorScheme, root.dataset.theme], ['light dark', 'system']);
});
