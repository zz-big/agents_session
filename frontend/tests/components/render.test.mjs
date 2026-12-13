import assert from 'node:assert/strict';
import { test, before } from 'node:test';
import { build } from 'vite';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import labels from '../../../i18n/desktop.zh-CN.json' with { type: 'json' };

let SessionBrowser, Reader, App, Sidebar, ProjectPicker, Conversation;
before(async () => {
  await build({ configFile: false, logLevel: 'silent', build: {
    ssr: 'tests/render-entry.tsx', outDir: 'build/component-tests', emptyOutDir: true,
    rollupOptions: { output: { entryFileNames: 'render-entry.js' } },
  } });
  ({ SessionBrowser, Reader, App, Sidebar, ProjectPicker, Conversation } = await import('../../build/component-tests/render-entry.js'));
});
const session = { agent: 'example', nativeId: 'fixture' };
const summary = { session, provider: 'codex', title: '<img src="https://example.com/track" onerror="alert(1)">', cwd: '/work/example' };

test('untrusted session titles are text, with only bundled provider images rendered', () => {
  const markup = renderToStaticMarkup(createElement(SessionBrowser, { sessions: [summary], projects: [summary.cwd], selected: session, onSelect() {} }));
  assert(markup.includes('&lt;img'));
  assert(!markup.includes('<img src="https://'));
  assert(!markup.includes('onerror="'));
  assert(!markup.includes('<iframe'));
  assert(!markup.includes('<script'));
});

test('reader header escapes untrusted metadata before any message request', () => {
  let reads = 0;
  const markup = renderToStaticMarkup(createElement(Reader, { summary, loadPage: async () => { reads++; throw new Error('unexpected SSR I/O'); }, target: null, onBack() {} }));
  assert.equal(reads, 0);
  assert(markup.includes('&lt;img'));
  assert(!markup.includes('<img src="https://'));
  assert(markup.includes('aria-expanded="false"'));
});


test('application shell keeps the navigation rail separate from the collapsible project sidebar', () => {
  const markup = renderToStaticMarkup(createElement(App, { client: {
    projects: async () => { throw new Error('unexpected SSR I/O'); },
    selectProjects: async () => { throw new Error('unexpected SSR I/O'); },
    sessions: async () => ({ sessions: [], next: '' }),
    summary: async () => { throw new Error('unexpected SSR I/O'); },
    search: async () => ({ hits: [], next: '' }),
    loadPage: async () => { throw new Error('unexpected SSR I/O'); },
  } }));
  assert(markup.includes('icon-rail'));
  const rail = markup.match(/<nav class="icon-rail"[^>]*>([\s\S]*?)<\/nav>/)?.[1];
  assert(rail, 'navigation rail is missing');
  assert(rail.includes('app-settings'));
  const projectSidebar = markup.match(/<aside[^>]*id="app-sidebar"[^>]*>([\s\S]*?)<\/aside>/)?.[1];
  assert(projectSidebar);
  assert(!projectSidebar.includes('settings-trigger'));
  assert(markup.includes(`aria-label="${labels.collapseSidebar}"`));
  assert(markup.includes(`aria-label="${labels.connectProject}"`));
  assert(/<button\b[^>]*\bpopover[Tt]arget="app-settings"/.test(markup));
  assert(!markup.includes('provider-filters'));
});

test('closing the project sidebar keeps the navigation rail and expand control', () => {
  const markup = renderToStaticMarkup(createElement(Sidebar, {
    open: false, theme: 'system', onTheme() {}, onToggle() {}, onHome() {}, onSearch() {}, onConnect() {}, children: 'projects',
  }));
  assert(/<aside[^>]*hidden=""/.test(markup));
  assert(markup.includes('class="icon-rail"'));
  assert(markup.includes(`aria-label="${labels.expandSidebar}" aria-expanded="false"`));
});

test('project picker starts unselected and requires an actual changed selection', () => {
  const snapshot = { projects: [{ cwd: '/work/example', agents: ['codex'], selected: false, available: true }], selected: [], issues: [] };
  const gateway = { projects: async () => snapshot, selectProjects: async () => { throw new Error('unexpected SSR I/O'); } };
  const markup = renderToStaticMarkup(createElement(ProjectPicker, { gateway, initial: snapshot, onChanged() {}, onClose() {} }));
  assert(!markup.includes('checked=""'));
  assert(/<button[^>]*disabled=""/.test(markup));
  assert(markup.includes(labels.saveProjects) || markup.includes(labels.stopProjectCapture));
  assert(markup.includes(labels.projectConnectionNotice));
  assert(!markup.includes(labels.previewProjects));
});

const messageItem = (seq, kind, text, turnSeq = 0) => ({ session, seq, kind, text, turnSeq });
function conversation(entries, target = null) {
  const turns = new Map();
  for (const entry of entries) {
    const group = turns.get(entry.item.turnSeq) ?? [];
    group.push(entry); turns.set(entry.item.turnSeq, group);
  }
  return renderToStaticMarkup(createElement(Conversation, { turns: [...turns].map(([seq, entries]) => ({ seq, entries })), loadResults() { throw new Error('unexpected SSR I/O'); }, target }));
}

test('assistant-ui renders committed Markdown, GFM and syntax highlighting', () => {
  const markup = conversation([{ type: 'item', item: messageItem(0, 'assistant_message', '# Heading\n\n**strong** and `inline`\n\n- first\n- second\n\n| Name | Value |\n| --- | --- |\n| A | B |\n\n```js\nconst value = 42;\n```') }]);
  assert(markup.includes('<h1>Heading</h1>'));
  assert(markup.includes('<strong>strong</strong>'));
  assert(markup.includes('<li>first</li>'));
  assert(markup.includes('<table>'));
  assert(markup.includes('hljs-keyword'));
  assert(markup.includes('aui-code-header'));
  assert(markup.includes('data-position="0:0"'));
  assert(!markup.includes('textarea'));
  assert(!markup.includes('contenteditable="true"'));
});

test('assistant-ui keeps user text literal and does not merge adjacent reply positions', () => {
  const markup = conversation([
    { type: 'item', item: messageItem(0, 'user_message', '**literal** <script>unsafe()</script>') },
    { type: 'item', item: messageItem(1, 'assistant_message', 'first') },
    { type: 'item', item: messageItem(2, 'assistant_message', 'second') },
    { type: 'item', item: messageItem(0, 'assistant_message', 'next turn', 1) },
  ]);
  assert(markup.includes('**literal** &lt;script&gt;'));
  for (const position of ['0:0', '0:1', '0:2', '1:0']) assert(markup.includes(`data-position="${position}"`));
  assert.equal((markup.match(/class="assistant-message"/g) ?? []).length, 3);
  assert.equal((markup.match(/class="copy-reply"/g) ?? []).length, 3);
});

test('assistant-ui Markdown never mounts raw HTML, local images or remote trackers', () => {
  const markup = conversation([{ type: 'item', item: messageItem(0, 'assistant_message', '<script>alert(1)</script>\n\n<img src="https://example.com/raw" onerror="alert(1)">\n\n![tracker](https://example.com/track)\n\n![local](file:///tmp/private.png)\n\n[bad](javascript:alert%281%29)\n\n[local](file:///tmp/private)\n\n[good](https://example.com/docs)') }]);
  assert(!markup.includes('<script'));
  assert(!markup.includes('<img'));
  assert(!markup.includes('onerror='));
  assert(!markup.includes('href="javascript:'));
  assert(!markup.includes('href="file:'));
  assert(markup.includes('href="https://example.com/docs"'));
  assert(markup.includes('rel="noopener noreferrer"'));
});

test('targeted tool result opens an accessible library disclosure without losing its original position', () => {
  const entry = { type: 'tool', item: messageItem(0, 'tool_call', 'stored arguments'),
    call: { session, turnSeq: 0, itemSeq: 0, name: 'read_file', argSummary: 'path', resultItemSeq: 4, ok: null },
    result: { status: 'loaded', item: messageItem(4, 'tool_result', '<img src="https://example.com/result">') } };
  const markup = conversation([entry], { turnSeq: 0, itemSeq: 4 });
  assert(markup.includes('aria-expanded="true"'));
  assert(markup.includes('data-position="0:4"'));
  assert(markup.includes('&lt;img'));
  assert(!markup.includes('<img'));
  assert(!markup.includes(labels.succeeded));
  assert(!markup.includes(labels.failed));
});

test('reasoning and unlinked results remain distinct and searchable through expanded library disclosures', () => {
  const reasoning = conversation([{ type: 'item', item: messageItem(0, 'reasoning', '**reason**') }], { turnSeq: 0, itemSeq: 0 });
  assert(reasoning.includes('aria-expanded="true"'));
  assert(reasoning.includes('<strong>reason</strong>'));
  const result = conversation([{ type: 'result', item: messageItem(1, 'tool_result', 'retained result'), relation: 'unlinked' }], { turnSeq: 0, itemSeq: 1 });
  assert(result.includes(labels.unlinked));
  assert(result.includes('retained result'));
});

test('unknown fenced languages keep code text and a copy action', () => {
  const markup = conversation([{ type: 'item', item: messageItem(0, 'assistant_message', '```unknown-language\n<command> untouched\n```') }]);
  assert(markup.includes('unknown-language'));
  assert(markup.includes('&lt;command&gt; untouched'));
  assert(markup.includes(labels.copy));
});
