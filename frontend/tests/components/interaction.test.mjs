import assert from 'node:assert/strict';
import { test, before, after } from 'node:test';
import { Window } from 'happy-dom';
import { build } from 'vite';

const window = new Window({ url: 'http://localhost/' });
for (const name of ['window', 'document', 'navigator', 'HTMLElement', 'Node', 'MutationObserver', 'ResizeObserver', 'getComputedStyle', 'requestAnimationFrame', 'cancelAnimationFrame']) {
  Object.defineProperty(globalThis, name, { configurable: true, value: name === 'window' ? window : window[name] });
}
globalThis.IS_REACT_ACT_ENVIRONMENT = true;

let React, createRoot, Reader, labels;
before(async () => {
  const mode = process.env.NODE_ENV;
  await build({ configFile: false, logLevel: 'silent', build: {
    ssr: 'tests/render-entry.tsx', outDir: 'build/interaction-tests', emptyOutDir: true,
    rollupOptions: { output: { entryFileNames: 'render-entry.js' } },
  } });
  if (mode === undefined) delete process.env.NODE_ENV; else process.env.NODE_ENV = mode;
  React = (await import('react')).default;
  ({ createRoot } = await import('react-dom/client'));
  ({ Reader, labels } = await import('../../build/interaction-tests/render-entry.js'));
});
after(() => window.happyDOM.close());

const session = { agent: 'example', nativeId: 'fixture' };
const summary = { session, title: 'Fixture', cwd: '/work/example', project: '/work/example', branch: null, startedAt: null, lastActiveAt: null, turns: 1 };
const emptyPage = async () => ({ items: [], toolCalls: [], attachments: [], next: '' });
const detail = { summary, turns: [], usage: [] };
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
  const message = (turnSeq, kind) => ({ session, turnSeq, seq: kind === 'user_message' ? 0 : 1, kind, text: `${kind} ${turnSeq}` });
  const textKinds = new Set(['user_message', 'assistant_message']);
  let release;
  const gate = new Promise(resolve => { release = resolve; });
  const loadPage = async request => {
    const turn = request.anchor === null ? 9 : request.anchor;
    if (request.anchor !== null) await gate;
    const items = textKinds.has(request.kind) && request.direction === (request.anchor === null ? 'older' : 'newer') ? [message(turn, request.kind)] : [];
    return { items, toolCalls: [], attachments: [], next: '' };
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
