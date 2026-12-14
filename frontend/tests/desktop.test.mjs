import assert from 'node:assert/strict';
import { test } from 'node:test';
import { createDesktopClient } from '../src/bridge/desktop.ts';

const key = { agent: 'codex', nativeId: 'example-session' };
const scope = { selected: ['/work/example'] };
const row = { session: key, title: null, cwd: '/work/example/sub', project: '/work/example', branch: null, startedAt: null, lastActiveAt: '2026-01-01T00:00:00Z', turns: 3 };

test('project selection is sent to the real boundary and only the acknowledged scope is returned', async () => {
  const calls = []; const client = createDesktopClient(async (method, args) => { calls.push({ method, args }); return scope; });
  const signal = new AbortController().signal;
  const response = await client.selectProjects(['/work/example'], signal);
  assert.deepEqual(response.selected, ['/work/example']);
  assert.equal(calls[0].method, 'asx/internal/service.Desktop.SelectProjects');
  assert.deepEqual(calls[0].args, [['/work/example']]);
});

test('failed project save never substitutes a successful selection', async () => {
  const failure = new Error('settings not writable'); let count = 0;
  const client = createDesktopClient(async () => { count++; throw failure; });
  await assert.rejects(client.selectProjects(['/work/example'], new AbortController().signal), failure);
  assert.equal(count, 1);
});

test('the outline is one call that keeps turn positions and prompts', async () => {
  const calls = []; const client = createDesktopClient(async (method, args) => { calls.push({ method, args }); return [{ turnSeq: 0, prompt: 'first prompt' }, { turnSeq: 2, prompt: '' }]; });
  assert.deepEqual(await client.outline(key, new AbortController().signal), [{ seq: 0, prompt: 'first prompt' }, { seq: 2, prompt: '' }]);
  assert.deepEqual(calls, [{ method: 'asx/internal/service.Desktop.Outline', args: ['', key] }]);
  const unsafe = createDesktopClient(async () => [{ turnSeq: -1, prompt: 'x' }]);
  await assert.rejects(unsafe.outline(key, new AbortController().signal), /unsafe/);
});

test('the folder chooser maps a cancelled dialog to null', async () => {
  const signal = new AbortController().signal;
  const methods = [];
  const chosen = createDesktopClient(async method => { methods.push(method); return '/work/example'; });
  assert.equal(await chosen.chooseFolder(signal), '/work/example');
  assert.equal(methods[0], 'asx/internal/service.Desktop.ChooseFolder');
  const cancelled = createDesktopClient(async () => '');
  assert.equal(await cancelled.chooseFolder(signal), null);
});

test('existing item service is decoded without renumbering zero sequences or unknown values', async () => {
  let query;
  const client = createDesktopClient(async (method, args) => { assert.equal(method, 'asx/internal/service.Desktop.Items'); assert.equal(args[0], ''); query = args[1]; return { items: [
    { session: key, turnSeq: 0, seq: 0, kind: 'reasoning', text: null, call: null, attachments: [{ session: key, turnSeq: 0, itemSeq: 0, index: 0, kind: 'image', name: null, mediaType: 'image/png', bytes: 3, stored: true, path: null, openable: false }] },
    { session: key, turnSeq: 0, seq: 1, kind: 'tool_call', text: 'ls', call: { name: 'shell', argSummary: null, resultItemSeq: 0, ok: null }, attachments: [] },
  ], next: '' }; });
  const page = await client.loadPage({ session: key, anchor: 0, direction: 'newer', kind: 'reasoning', cursor: '' }, new AbortController().signal);
  assert.equal(page.items[0].seq, 0); assert.equal(page.items[0].text, null); assert.equal(page.items[0].call, null);
  assert.deepEqual(page.items[0].attachments, [{ session: key, turnSeq: 0, itemSeq: 0, index: 0, kind: 'image', name: null, mediaType: 'image/png', bytes: 3, stored: true, path: null, openable: false }]);
  assert.deepEqual(page.items[1].call, { name: 'shell', argSummary: null, resultItemSeq: 0, ok: null });
  assert.deepEqual(query.kinds, ['reasoning']); assert.equal(query.fromTurn, 0); assert.equal(query.backward, false); assert.equal(query.beforeTurn, null); assert.deepEqual(query.session, key);
});

test('unsafe positions and malformed project selections fail explicitly', async () => {
  const signal = new AbortController().signal;
  const unsafe = createDesktopClient(async () => ({ items: [{ session: key, turnSeq: 0, seq: Number.MAX_SAFE_INTEGER + 1, kind: 'assistant_message', text: 'value', call: null, attachments: [] }], next: '' }));
  await assert.rejects(unsafe.loadPage({ session: key, anchor: 0, direction: 'newer', kind: 'assistant_message', cursor: '' }, signal), /unsafe/);
  const malformed = createDesktopClient(async () => ({ selected: 'invalid' }));
  await assert.rejects(malformed.projects(signal), /array/);
});

test('sessions page one project and search keeps opaque cursors with session context', async () => {
  const requests = []; const client = createDesktopClient(async (method, args) => {
    requests.push({ method, args });
    if (method.endsWith('Desktop.Sessions')) return { sessions: [row], next: 'next-session' };
    return { hits: [{ session: key, title: 'Example', project: '/work/example', at: null, field: 'title', turnSeq: null, itemSeq: null, snippet: 'found' }], next: 'next-search' };
  });
  const signal = new AbortController().signal;
  const rows = await client.sessions('/work/example', 'opaque', signal);
  assert.deepEqual(requests[0].args, ['', { project: '/work/example', cursor: 'opaque' }]);
  assert.equal(rows.sessions[0].title, null); assert.equal(rows.sessions[0].turns, 3); assert.equal('provider' in rows.sessions[0], false); assert.equal(rows.next, 'next-session');
  const hits = await client.search('found', 'query-cursor', signal);
  assert.equal(hits.hits[0].target.position, null); assert.equal(hits.hits[0].title, 'Example'); assert.equal(hits.next, 'next-search');
  assert.equal(requests[1].method, 'asx/internal/service.Desktop.Search'); assert.equal(requests[1].args[1].cursor, 'query-cursor');
});

test('session detail decodes usage and rejects a different session', async () => {
  const signal = new AbortController().signal;
  const client = createDesktopClient(async (method, args) => { assert.equal(method, 'asx/internal/service.Desktop.Session'); assert.deepEqual(args, ['', key]); return { ...row, agentVersion: null, models: ['model-a'], inputTokens: 10, outputTokens: 2, cacheRead: 0 }; });
  const detail = await client.summary(key, signal);
  assert.equal(detail.title, null); assert.deepEqual(detail.models, ['model-a']); assert.equal(detail.inputTokens, 10);
  const other = createDesktopClient(async () => ({ ...row, session: { agent: 'codex', nativeId: 'other' }, agentVersion: null, models: [], inputTokens: 0, outputTokens: 0, cacheRead: 0 }));
  await assert.rejects(other.summary(key, signal), /another session/);
});

test('notices keep the newest few, fold repeats of one message and dismiss by id', async () => {
  const { createNotices } = await import('../src/app/notices.ts');
  const store = createNotices(2);
  let changes = 0;
  store.subscribe(() => changes++);
  store.push(new Error('a'));
  store.push('b');
  const repeated = store.push(new Error('a'));
  assert.deepEqual(store.snapshot().map(notice => notice.message), ['b', 'a']);
  store.push(new Error('c'));
  assert.deepEqual(store.snapshot().map(notice => notice.message), ['a', 'c']);
  store.dismiss(repeated);
  store.dismiss(repeated);
  assert.deepEqual(store.snapshot().map(notice => notice.message), ['c']);
  assert.equal(changes, 5);
});

test('referenced attachments are revealed and opened through the native file service by key only', async () => {
  const key = { agent: 'kimi', nativeId: 'conv-a' }, ref = { session: key, turnSeq: 0, itemSeq: 0, index: 2 };
  const calls = [];
  const client = createDesktopClient(async (method, args) => { calls.push([method, args]); return null; });
  await client.revealAttachment(ref, new AbortController().signal);
  await client.openAttachment(ref, new AbortController().signal);
  assert.deepEqual(calls, [
    ['asx/internal/service.Desktop.RevealAttachment', [{ session: key, turnSeq: 0, itemSeq: 0, index: 2 }]],
    ['asx/internal/service.Desktop.OpenAttachment', [{ session: key, turnSeq: 0, itemSeq: 0, index: 2 }]],
  ]);
});

test('attachment content is decoded from base64 and save asks Desktop to show the save dialog', async () => {
  const key = { agent: 'codex', nativeId: 'session-a' }, ref = { session: key, turnSeq: 1, itemSeq: 2, index: 0 };
  const calls = [];
  const client = createDesktopClient(async (method, args) => {
    calls.push([method, args]);
    return method.endsWith('.Desktop.Attachment') ? { fileName: 'image-2-2-1.png', mediaType: 'image/png', data: 'cG5n' } : true;
  });
  const content = await client.attachment(ref, new AbortController().signal);
  assert.equal(content.fileName, 'image-2-2-1.png');
  assert.deepEqual([...content.data], [112, 110, 103]);
  assert.equal(await client.saveAttachment(ref, new AbortController().signal), true);
  assert.deepEqual(calls, [
    ['asx/internal/service.Desktop.Attachment', ['', { session: key, turnSeq: 1, itemSeq: 2, index: 0 }]],
    ['asx/internal/service.Desktop.SaveAttachment', ['', { session: key, turnSeq: 1, itemSeq: 2, index: 0 }]],
  ]);
  await assert.rejects(createDesktopClient(async () => ({ items: [{ session: key, turnSeq: ref.turnSeq, seq: ref.itemSeq, kind: 'user_message', text: '', call: null, attachments: [{ ...ref, kind: 'video', name: null, mediaType: 'video/mp4', bytes: 1, stored: true }] }], next: '' })).loadPage({ session: key, anchor: 0, direction: 'newer', kind: 'user_message', cursor: '' }, new AbortController().signal), /attachment kind/);
});

test('agent names come from the backend list and reject malformed rows', async () => {
  const signal = new AbortController().signal, methods = [];
  const client = createDesktopClient(async method => { methods.push(method); return [{ agent: 'codex', displayName: 'Codex' }, { agent: 'future', displayName: 'Future Agent' }]; });
  assert.deepEqual(await client.agents(signal), [{ agent: 'codex', displayName: 'Codex' }, { agent: 'future', displayName: 'Future Agent' }]);
  assert.equal(methods[0], 'asx/internal/service.Desktop.Agents');
  await assert.rejects(createDesktopClient(async () => [{ agent: 'codex' }]).agents(signal), /expected text/);
});

test('older pages ask the backend to read backward before the anchor, or from the end', async () => {
  const { itemRequest } = await import('../src/bridge/desktop.ts');
  const key = { agent: 'codex', nativeId: 'session-a' };
  assert.deepEqual(itemRequest({ session: key, anchor: 4, direction: 'older', kind: 'user_message', cursor: 'c' }),
    { session: key, kinds: ['user_message'], limit: 100, cursor: 'c', fromTurn: 0, beforeTurn: 4, backward: true });
  assert.equal(itemRequest({ session: key, anchor: null, direction: 'older', kind: 'user_message', cursor: '' }).beforeTurn, null);
  assert.equal(itemRequest({ session: key, anchor: 4, direction: 'newer', kind: 'user_message', cursor: '' }).fromTurn, 4);
});

test('integration calls name the agent, and unknown states are rejected rather than shown', async () => {
  const calls = [];
  const reply = { command: { state: 'installed', path: '/Users/me/.local/bin/asx' }, skills: [{ agent: 'claudecode', displayName: 'Claude Code', state: 'outdated', path: '/Users/me/.claude/skills/asx' }] };
  const client = createDesktopClient(async (method, args) => { calls.push({ method, args }); return reply; });
  const got = await client.installSkill('claudecode', new AbortController().signal);
  assert.deepEqual(calls, [{ method: 'asx/internal/service.Desktop.InstallSkill', args: ['claudecode'] }]);
  assert.equal(got.skills[0].state, 'outdated');
  const odd = createDesktopClient(async () => ({ command: { state: 'half', path: '' }, skills: [] }));
  await assert.rejects(odd.integrations(new AbortController().signal), /unknown integration state/);
});

test('search hits with fields the desktop does not offer are rejected', async () => {
  const hit = { session: { agent: 'codex', nativeId: 's' }, turnSeq: 0, itemSeq: 0, title: null, project: '/work', at: null, snippet: 'x', field: 'reasoning' };
  const client = createDesktopClient(async () => ({ hits: [hit], next: '' }));
  await assert.rejects(client.search('x', '', new AbortController().signal), /unknown search field/);
});

test('remote access replies are validated and unknown states rejected', async () => {
  const reply = { state: 'running', loginUrl: '', stalled: false, address: 'asx-mac.example.ts.net', error: '', devices: [{ id: 'n2', name: 'guest', user: 'friend@example.com', lastSeen: '2026-01-02T03:04:05Z', status: 'waiting' }] };
  const calls = [];
  const client = createDesktopClient(async (method, args) => { calls.push({ method, args }); return reply; });
  const got = await client.allowDevice('n2', new AbortController().signal);
  assert.deepEqual(calls, [{ method: 'asx/internal/service.Desktop.AllowDevice', args: ['n2'] }]);
  assert.equal(got.devices[0].name, 'guest');
  assert.equal(got.devices[0].status, 'waiting');
  const none = createDesktopClient(async () => ({ ...reply, devices: null }));
  assert.deepEqual((await none.remoteAccess(new AbortController().signal)).devices, []);
  const strange = createDesktopClient(async () => ({ ...reply, devices: [{ ...reply.devices[0], status: 'maybe' }] }));
  await assert.rejects(strange.remoteAccess(new AbortController().signal), /unknown device status/);
  const odd = createDesktopClient(async () => ({ ...reply, state: 'half' }));
  await assert.rejects(odd.remoteAccess(new AbortController().signal), /unknown remote access state/);
  const unflagged = createDesktopClient(async () => ({ ...reply, stalled: undefined }));
  await assert.rejects(unflagged.remoteAccess(new AbortController().signal), /expected boolean/);
});

test('a machine view sends its machine with every read and keeps machine management unscoped', async () => {
  const calls = [];
  const client = createDesktopClient(async (method, args) => {
    calls.push([method.split('.').pop(), args]);
    if (method.endsWith('Projects')) return { selected: ['/elsewhere/app'] };
    if (method.endsWith('ProbeMachine')) return { online: false, sessions: 0, problem: 'noAnswer', error: 'no answer' };
    return { machines: ['asx-studio'], problem: '' };
  });
  const signal = new AbortController().signal, studio = client.on('asx-studio');
  assert.equal(client.on(''), client);
  assert.deepEqual(await studio.projects(signal), { selected: ['/elsewhere/app'] });
  assert.deepEqual(await studio.probeMachine('asx-studio', signal), { online: false, sessions: 0, problem: 'noAnswer', error: 'no answer' });
  assert.deepEqual(await studio.addMachine('asx-studio', signal), { machines: ['asx-studio'], problem: '' });
  assert.deepEqual(calls, [['Projects', ['asx-studio']], ['ProbeMachine', ['asx-studio']], ['AddMachine', ['asx-studio']]]);
  await assert.rejects(createDesktopClient(async () => ({ online: 'yes', sessions: 0, problem: '', error: '' })).probeMachine('asx-studio', signal), /boolean/);
  await assert.rejects(createDesktopClient(async () => ({ machines: [], problem: 'sideways' })).addMachine('asx-studio', signal), /unknown machine problem/);
});
