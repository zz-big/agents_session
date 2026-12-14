import assert from 'node:assert/strict';
import { test, before, after } from 'node:test';
import { Window } from 'happy-dom';
import { build } from 'vite';

const window = new Window({ url: 'http://localhost/' });
for (const name of ['window', 'document', 'navigator', 'HTMLElement', 'Node', 'MutationObserver', 'ResizeObserver', 'getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame']) {
  Object.defineProperty(globalThis, name, { configurable: true, value: name === 'window' ? window : window[name] });
}
globalThis.IS_REACT_ACT_ENVIRONMENT = true;

let React, createRoot, Reader, labels, useMachineProjects, App;
before(async () => {
  const mode = process.env.NODE_ENV;
  await build({ configFile: false, logLevel: 'silent', build: {
    ssr: 'tests/render-entry.tsx', outDir: 'build/interaction-tests', emptyOutDir: true,
    rollupOptions: { output: { entryFileNames: 'render-entry.js' } },
  } });
  if (mode === undefined) delete process.env.NODE_ENV; else process.env.NODE_ENV = mode;
  React = (await import('react')).default;
  ({ createRoot } = await import('react-dom/client'));
  ({ Reader, labels, useMachineProjects, App } = await import('../../build/interaction-tests/render-entry.js'));
});
after(() => window.happyDOM.close());

const session = { agent: 'example', nativeId: 'fixture' };
const summary = { session, title: 'Fixture', cwd: '/work/example', project: '/work/example', branch: null, startedAt: null, lastActiveAt: null, turns: 1 };
const emptyPage = async () => ({ items: [], next: '' });
const detail = { summary, turns: [], usage: [] };
const pane = { width: 280, min: 200, max: 420, resize() {}, commit() {}, reset() {} };
const settle = () => React.act(() => new Promise(resolve => setTimeout(resolve, 0)));

test('the reader reload button reads the turn outline and session details again, not only the messages', async () => {
  const calls = { detail: 0, outline: 0, pages: 0 };
  const container = document.createElement('div');
  document.body.append(container);
  const root = createRoot(container);
  await React.act(() => root.render(React.createElement(Reader, {
    summary,
    loadDetail: async () => { calls.detail++; return detail; },
    loadOutline: async () => { calls.outline++; return []; },
    loadPage: (...args) => { calls.pages++; return emptyPage(...args); },
    attachments: { load: emptyPage, save: emptyPage, reveal: emptyPage, open: emptyPage, report() {} },
    target: null,
    infoPane: pane,
  })));
  await settle();
  assert.deepEqual([calls.detail, calls.outline], [1, 1]);
  const pagesBefore = calls.pages;
  const reload = container.querySelector(`button[aria-label="${labels.reload}"]`);
  await React.act(() => reload.dispatchEvent(new window.MouseEvent('click', { bubbles: true })));
  await settle();
  assert.deepEqual([calls.detail, calls.outline], [2, 2]);
  assert(calls.pages > pagesBefore);
  await React.act(() => root.unmount());
});

test('jumping to an unloaded turn keeps the shown turns until the target turn arrives', async () => {
  const message = (turnSeq, kind) => ({ session, turnSeq, seq: kind === 'user_message' ? 0 : 1, kind, text: `${kind} ${turnSeq}`, call: null, attachments: [] });
  const textKinds = new Set(['user_message', 'assistant_message']);
  let release;
  const gate = new Promise(resolve => { release = resolve; });
  const loadPage = async request => {
    const turn = request.anchor === null ? 9 : request.anchor;
    if (request.anchor !== null) await gate;
    const items = textKinds.has(request.kind) && request.direction === (request.anchor === null ? 'older' : 'newer') ? [message(turn, request.kind)] : [];
    return { items, next: '' };
  };
  const container = document.createElement('div');
  document.body.append(container);
  const root = createRoot(container);
  await React.act(() => root.render(React.createElement(Reader, {
    summary,
    loadDetail: async () => detail,
    loadOutline: async () => [{ seq: 2, prompt: 'two' }, { seq: 9, prompt: 'nine' }],
    loadPage,
    attachments: { load: emptyPage, save: emptyPage, reveal: emptyPage, open: emptyPage, report() {} },
    target: null,
    infoPane: pane,
  })));
  await settle();
  const shownTurns = () => [...new Set([...container.querySelectorAll('[data-turn]')].map(element => element.dataset.turn))];
  assert.deepEqual(shownTurns(), ['9']);
  const jump = container.querySelector('button[aria-label="3 two"]');
  await React.act(() => jump.dispatchEvent(new window.MouseEvent('click', { bubbles: true })));
  await settle();
  assert.deepEqual(shownTurns(), ['9']);
  await React.act(async () => { release(); });
  await settle();
  assert.deepEqual(shownTurns(), ['2']);
  await React.act(() => root.unmount());
});

test('the resize handle widens its pane by keyboard, saves the width, and a double click restores the default', async () => {
  const { ResizeHandle, usePaneWidth, sidebarPane } = await import('../../build/interaction-tests/render-entry.js');
  const values = new Map();
  const store = { getItem: key => values.get(key) ?? null, setItem: (key, value) => { values.set(key, value); }, removeItem: key => { values.delete(key); } };
  const Harness = () => React.createElement(ResizeHandle, { pane: usePaneWidth(store, sidebarPane), edge: 'end', label: 'Resize' });
  const container = document.createElement('div');
  document.body.append(container);
  const root = createRoot(container);
  await React.act(() => root.render(React.createElement(Harness)));
  const handle = () => container.querySelector('[role="separator"]');
  const key = async (name, shiftKey = false) => React.act(() => handle().dispatchEvent(new window.KeyboardEvent('keydown', { key: name, shiftKey, bubbles: true })));
  await key('ArrowRight');
  assert.equal(handle().getAttribute('aria-valuenow'), String(sidebarPane.initial + 16));
  assert.equal(values.get(sidebarPane.key), String(sidebarPane.initial + 16));
  await key('End');
  assert.equal(handle().getAttribute('aria-valuenow'), String(sidebarPane.max));
  await key('ArrowRight', true);
  assert.equal(handle().getAttribute('aria-valuenow'), String(sidebarPane.max));
  await React.act(() => handle().dispatchEvent(new window.MouseEvent('dblclick', { bubbles: true })));
  assert.equal(handle().getAttribute('aria-valuenow'), String(sidebarPane.initial));
  assert.equal(values.has(sidebarPane.key), false);
  await React.act(() => root.unmount());
});

test('a handle on the start edge of a pane widens it when moved left', async () => {
  const { ResizeHandle, usePaneWidth, sidebarPane } = await import('../../build/interaction-tests/render-entry.js');
  const store = { getItem: () => null, setItem() {}, removeItem() {} };
  const Harness = () => React.createElement(ResizeHandle, { pane: usePaneWidth(store, sidebarPane), edge: 'start', label: 'Resize' });
  const container = document.createElement('div');
  document.body.append(container);
  const root = createRoot(container);
  await React.act(() => root.render(React.createElement(Harness)));
  const handle = container.querySelector('[role="separator"]');
  await React.act(() => handle.dispatchEvent(new window.KeyboardEvent('keydown', { key: 'ArrowLeft', bubbles: true })));
  assert.equal(handle.getAttribute('aria-valuenow'), String(sidebarPane.initial + 16));
  await React.act(() => root.unmount());
});

test('another machine\'s project list tries again by itself after it fails, until it loads', async () => {
  let calls = 0, seen = null;
  const load = async () => { calls++; if (calls < 3) throw new Error('not up yet'); return { selected: ['/elsewhere/app'] }; };
  function Probe() { seen = useMachineProjects(load, 1).state; return null; }
  const container = document.createElement('div');
  document.body.append(container);
  const root = createRoot(container);
  await React.act(() => root.render(React.createElement(Probe)));
  for (let i = 0; i < 20 && seen?.phase !== 'ready'; i++) await React.act(() => new Promise(resolve => setTimeout(resolve, 5)));
  assert.equal(calls, 3);
  assert.deepEqual(seen, { phase: 'ready', value: { selected: ['/elsewhere/app'] } });
  await React.act(() => new Promise(resolve => setTimeout(resolve, 10)));
  assert.equal(calls, 3, 'stops retrying once loaded');
  await React.act(() => root.unmount());
  container.remove();
});

test('the app opens on this Mac every time, and another machine chosen in the picker is read-only', async () => {
  const storage = { values: new Map([['asx.machine', 'asx-studio']]), getItem(k) { return this.values.get(k) ?? null; }, setItem(k, v) { this.values.set(k, v); }, removeItem(k) { this.values.delete(k); } };
  const view = machine => ({
    machine, projects: async () => machine === '' ? { selected: [] } : { selected: ['/elsewhere/app'] }, sessions: async () => ({ sessions: [], next: '' }),
    search: async () => ({ hits: [], next: '' }), summary: async () => { throw new Error('unused'); },
  });
  const client = {
    ...view(''), agents: async () => [], selectProjects: async () => ({ selected: [] }), chooseFolder: async () => '',
    machines: async () => ['asx-studio'], probeMachine: async () => ({ online: true, sessions: 1, problem: '', error: '' }),
    on(machine) { return machine === '' ? this : { ...this, ...view(machine) }; },
  };
  const container = document.createElement('div');
  document.body.append(container);
  const root = createRoot(container);
  const footer = () => container.querySelector('.sidebar-footer .machine-trigger span').textContent;
  await React.act(() => root.render(React.createElement(App, { client, storage, reload() {} })));
  await settle();
  assert.equal(footer(), labels.thisMachine, 'starts on this Mac even with an old choice stored');
  assert(container.textContent.includes(labels.addProject));
  await React.act(() => container.querySelector('.machine-trigger').dispatchEvent(new window.MouseEvent('click', { bubbles: true })));
  await settle();
  const studio = [...container.querySelectorAll('[role="menuitemradio"]')].find(item => item.textContent.includes('asx-studio'));
  await React.act(() => studio.dispatchEvent(new window.MouseEvent('click', { bubbles: true })));
  await settle();
  assert.equal(footer(), 'asx-studio');
  assert(!container.textContent.includes(labels.addProject));
  await React.act(() => root.unmount());
  container.remove();
});
