import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { test } from 'node:test';
import { createDesktopClient } from '../src/bridge/desktop.ts';

const replies = JSON.parse(readFileSync(new URL('./fixtures/desktop-replies.json', import.meta.url), 'utf8'));
const prefix = 'asx/internal/service.Desktop.';
const key = { agent: 'example', nativeId: 'example' };
const attachment = { session: key, turnSeq: 1, itemSeq: 1, index: 0 };

function nulls(value, path = 'reply') {
  if (value === null) return [path];
  if (value instanceof Uint8Array || typeof value !== 'object') return [];
  return Object.entries(value).flatMap(([k, v]) => nulls(v, `${path}.${k}`));
}

test('the client decodes every Desktop reply the Go side sends and reads every field it fills', async () => {
  const called = new Set();
  const client = createDesktopClient(async method => {
    assert.ok(method.startsWith(prefix), method);
    const name = method.slice(prefix.length);
    assert.ok(Object.hasOwn(replies, name), `Desktop has no method ${name}`);
    called.add(name);
    return replies[name];
  });
  const signal = new AbortController().signal;
  const calls = {
    machines: () => client.machines(signal),
    probeMachine: () => client.probeMachine('example', signal),
    addMachine: () => client.addMachine('example', signal),
    removeMachine: () => client.removeMachine('example', signal),
    discoverMachines: () => client.discoverMachines(signal),
    agents: () => client.agents(signal),
    captureProblems: () => client.captureProblems(signal),
    integrations: () => client.integrations(signal),
    installSkill: () => client.installSkill('example', signal),
    removeSkill: () => client.removeSkill('example', signal),
    remoteAccess: () => client.remoteAccess(signal),
    setRemoteAccess: () => client.setRemoteAccess(true, signal),
    forgetRemoteAccess: () => client.forgetRemoteAccess(signal),
    openRemoteLogin: () => client.openRemoteLogin(signal),
    uninstall: () => client.uninstall({ deleteData: false, skipSignOut: false }, signal),
    about: () => client.about(signal),
    openLatestRelease: () => client.openLatestRelease(signal),
    openRepository: () => client.openRepository(signal),
    openIssues: () => client.openIssues(signal),
    projects: () => client.projects(signal),
    selectProjects: () => client.selectProjects(['/work/example'], signal),
    chooseFolder: () => client.chooseFolder(signal),
    sessions: () => client.sessions('/work/example', '', signal),
    summary: () => client.summary(key, signal),
    search: () => client.search('example', '', signal),
    loadPage: () => client.loadPage({ session: key, anchor: 0, direction: 'newer', kind: 'user_message', cursor: '' }, signal),
    outline: () => client.outline(key, signal),
    attachment: () => client.attachment(attachment, signal),
    saveAttachment: () => client.saveAttachment(attachment, signal),
    revealAttachment: () => client.revealAttachment(attachment, signal),
    openAttachment: () => client.openAttachment(attachment, signal),
  };
  for (const [name, call] of Object.entries(calls)) {
    const decoded = await call();
    assert.deepEqual(nulls(decoded, name), [], `${name} decoded a field the Go reply fills as null; the names differ`);
  }
  assert.deepEqual([...called].sort(), Object.keys(replies).sort());
});
