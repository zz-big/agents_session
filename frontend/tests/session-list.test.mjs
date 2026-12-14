import assert from 'node:assert/strict';
import { test } from 'node:test';
import { SessionList } from '../src/features/projects/session-list.ts';

function rows(from, count) {
  return Array.from({ length: count }, (_, i) => ({ session: { agent: 'codex', nativeId: `s-${from + i}` } }));
}

function harness() {
  const calls = [];
  const load = (project, cursor, signal) => new Promise((resolve, reject) => calls.push({ cursor, signal, resolve, reject }));
  const states = [];
  const list = new SessionList(load, '/work/example', state => states.push(state));
  const settle = () => new Promise(resolve => setImmediate(resolve));
  return { list, calls, states, settle };
}

test('refreshing the first page keeps the known next cursor so paging controls stay put', async () => {
  const { list, calls, states, settle } = harness();
  list.start();
  calls[0].resolve({ sessions: rows(0, 50), next: 'c1' });
  await settle();
  list.refreshFirstPage();
  assert.equal(calls.length, 2);
  assert.deepEqual([states.at(-1).phase, states.at(-1).next, states.at(-1).sessions.length], ['loading', 'c1', 50]);
});

test('collapsing while a further page is loading drops that page and resumes first-page refresh', async () => {
  const { list, calls, settle } = harness();
  list.start();
  calls[0].resolve({ sessions: rows(0, 50), next: 'c1' });
  await settle();
  list.loadMore();
  assert.equal(calls[1].cursor, 'c1');
  list.reset();
  assert.equal(calls[1].signal.aborted, true);
  calls[1].resolve({ sessions: rows(50, 10), next: '' });
  calls[2].resolve({ sessions: rows(0, 50), next: 'c1' });
  await settle();
  assert.equal(list.state.sessions.length, 50);
  list.refreshFirstPage();
  assert.equal(calls.length, 4);
  assert.equal(calls[3].cursor, '');
});

test('after loading a further page the list stops refreshing the first page until it is reset', async () => {
  const { list, calls, settle } = harness();
  list.start();
  calls[0].resolve({ sessions: rows(0, 50), next: 'c1' });
  await settle();
  list.loadMore();
  calls[1].resolve({ sessions: rows(50, 10), next: '' });
  await settle();
  assert.equal(list.state.sessions.length, 60);
  list.refreshFirstPage();
  assert.equal(calls.length, 2);
});
