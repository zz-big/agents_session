import assert from 'node:assert/strict';
import { test } from 'node:test';
import { applyTheme, changeLanguage, clampWidth, readLanguage, readPaneWidth, readTheme, sidebarPane, takeReopenSettings } from '../src/app/preferences.ts';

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

test('changing the language saves it and reloads, and choosing the current one does nothing', () => {
  const store = storage({});
  let reloads = 0;
  assert.equal(readLanguage(store), 'system');
  changeLanguage(store, 'system', () => reloads++);
  assert.equal(reloads, 0);
  changeLanguage(store, 'en', () => reloads++);
  assert.equal(store.values.get('asx.language'), 'en');
  assert.equal(reloads, 1);
});

test('an unknown saved language is discarded and the system language is used', () => {
  const store = storage({ 'asx.language': 'fr' });
  assert.equal(readLanguage(store), 'system');
  assert.equal(store.values.has('asx.language'), false);
});

test('changing the language reopens settings once after the reload, and a plain start does not', () => {
  const store = storage({});
  assert.equal(takeReopenSettings(store), false);
  changeLanguage(store, 'en', () => {});
  assert.equal(takeReopenSettings(store), true);
  assert.equal(takeReopenSettings(store), false);
  changeLanguage(store, 'en', () => {});
  assert.equal(takeReopenSettings(store), false);
});

test('a saved pane width within its range is read back and an absent one uses the default', () => {
  assert.equal(readPaneWidth(storage({ 'asx.sidebarWidth': '320' }), sidebarPane), 320);
  assert.equal(readPaneWidth(storage({}), sidebarPane), sidebarPane.initial);
});

test('a saved pane width that is out of range or not a whole number is discarded', () => {
  for (const stored of ['9999', '10', 'wide', '300.5']) {
    const store = storage({ 'asx.sidebarWidth': stored });
    assert.equal(readPaneWidth(store, sidebarPane), sidebarPane.initial, stored);
    assert.equal(store.values.has('asx.sidebarWidth'), false, stored);
  }
});

test('a dragged pane width is rounded and kept within its range', () => {
  assert.equal(clampWidth(sidebarPane, 10), sidebarPane.min);
  assert.equal(clampWidth(sidebarPane, 5000), sidebarPane.max);
  assert.equal(clampWidth(sidebarPane, 300.6), 301);
});
