import assert from 'node:assert/strict';
import { test } from 'node:test';
import { ProjectEdits } from '../src/features/projects/projects.ts';

function harness(initial) {
  const calls = [], shown = [];
  const select = (paths, signal) => new Promise((resolve, reject) => calls.push({ paths, signal, resolve, reject }));
  const edits = new ProjectEdits(select, selection => shown.push(selection.selected));
  edits.known(initial);
  return { calls, shown, edits };
}
const settle = () => new Promise(resolve => setImmediate(resolve));
const selection = selected => ({ selected, projects: [] });

test('two quick removals apply one after the other, each on the result of the last', async () => {
  const { calls, shown, edits } = harness(['/a', '/b', '/c']);
  const signal = new AbortController().signal;
  const first = edits.apply(paths => paths.filter(p => p !== '/a'), signal);
  const second = edits.apply(paths => paths.filter(p => p !== '/b'), signal);
  await settle();
  assert.equal(calls.length, 1);
  assert.deepEqual(calls[0].paths, ['/b', '/c']);
  calls[0].resolve(selection(['/b', '/c']));
  await first; await settle();
  assert.equal(calls.length, 2);
  assert.deepEqual(calls[1].paths, ['/c']);
  calls[1].resolve(selection(['/c']));
  await second;
  assert.deepEqual(shown, [['/b', '/c'], ['/c']]);
});

test('a failed edit rejects only itself and the next edit starts from the last confirmed selection', async () => {
  const { calls, edits } = harness(['/a', '/b']);
  const signal = new AbortController().signal;
  const failed = edits.apply(paths => paths.filter(p => p !== '/a'), signal);
  const next = edits.apply(paths => [...paths, '/c'], signal);
  await settle();
  calls[0].reject(new Error('refused'));
  await assert.rejects(failed, /refused/);
  await settle();
  assert.deepEqual(calls[1].paths, ['/a', '/b', '/c']);
  calls[1].resolve(selection(['/a', '/b', '/c']));
  await next;
});

test('an edit that changes nothing sends nothing, and edits before the selection is known are skipped', async () => {
  const { calls, edits } = harness(null);
  const signal = new AbortController().signal;
  await edits.apply(paths => [...paths, '/a'], signal);
  edits.known(['/a']);
  await edits.apply(() => null, signal);
  assert.equal(calls.length, 0);
});
