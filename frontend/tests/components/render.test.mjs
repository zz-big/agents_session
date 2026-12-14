import assert from 'node:assert/strict';
import { test, before } from 'node:test';
import { build } from 'vite';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import labels from '../../../i18n/desktop.zh-CN.json' with { type: 'json' };

let ProjectSection, Reader, App, Sidebar, Conversation, SearchDialog, AgentIcon, AgentNames, agentList;
before(async () => {
  await build({ configFile: false, logLevel: 'silent', build: {
    ssr: 'tests/render-entry.tsx', outDir: 'build/component-tests', emptyOutDir: true,
    rollupOptions: { output: { entryFileNames: 'render-entry.js' } },
  } });
  ({ ProjectSection, Reader, App, Sidebar, Conversation, SearchDialog, AgentIcon, AgentNames, agentList } = await import('../../build/component-tests/render-entry.js'));
});
const session = { agent: 'example', nativeId: 'fixture' };
const summary = { session, title: '<img src="https://example.com/track" onerror="alert(1)">', cwd: '/work/example', project: '/work/example', branch: null, startedAt: null, lastActiveAt: null, turns: 0 };
const ssrOnly = async () => { throw new Error('unexpected SSR I/O'); };

test('project sections render the folder name and untrusted titles as text', () => {
  const markup = renderToStaticMarkup(createElement(ProjectSection, { project: '/work/example', load: async () => ({ sessions: [], next: '' }), selected: session, now: 0, onSelect() {}, onRemove() {} }));
  assert(markup.includes('>example<'));
  assert(markup.includes(`${labels.removeProject} example`));
  assert(!markup.includes('<script'));
});

test('reader header escapes untrusted metadata before any message request', () => {
  let reads = 0;
  const markup = renderToStaticMarkup(createElement(Reader, { summary, loadDetail: ssrOnly, loadPage: async () => { reads++; throw new Error('unexpected SSR I/O'); }, target: null, onBack() {} }));
  assert.equal(reads, 0);
  assert(markup.includes('&lt;img'));
  assert(!markup.includes('<img src="https://'));
  assert(markup.includes('aria-expanded="false"'));
});

test('application shell offers folder selection and search without a candidate list', () => {
  const markup = renderToStaticMarkup(createElement(App, { client: {
    agents: ssrOnly, projects: ssrOnly, selectProjects: ssrOnly, chooseFolder: ssrOnly,
    sessions: async () => ({ sessions: [], next: '' }), summary: ssrOnly,
    search: async () => ({ hits: [], next: '' }), loadPage: ssrOnly,
  } }));
  const sidebar = markup.match(/<aside[^>]*id="app-sidebar"[^>]*>([\s\S]*?)<\/aside>/)?.[1];
  assert(sidebar);
  assert(sidebar.includes(labels.addProject));
  assert(sidebar.includes(labels.search));
  assert(/<button\b[^>]*\bpopover[Tt]arget="app-settings"/.test(sidebar));
  assert(markup.includes('class="search-dialog"'));
  assert(!markup.includes('type="checkbox"'));
});

test('closing the sidebar keeps an expand control', () => {
  const markup = renderToStaticMarkup(createElement(Sidebar, {
    open: false, theme: 'system', onTheme() {}, onToggle() {}, onSearch() {}, onAddProject() {}, children: 'projects',
  }));
  assert(/<aside[^>]*hidden=""/.test(markup));
  assert(markup.includes(`aria-label="${labels.expandSidebar}" aria-expanded="false"`));
});

test('search dialog starts closed with a prompt and no results', () => {
  const markup = renderToStaticMarkup(createElement(SearchDialog, { open: false, search: ssrOnly, onOpen() {}, onClose() {} }));
  assert(!markup.includes(' open=""'));
  assert(markup.includes(labels.searchPrompt));
});

const ssrAttachments = { load: ssrOnly, save: ssrOnly, reveal: ssrOnly, open: ssrOnly, report(cause) { throw cause; } };
const messageItem = (seq, kind, text, turnSeq = 0) => ({ session, seq, kind, text, turnSeq });
function conversation(entries, target = null) {
  const turns = new Map();
  for (const entry of entries) {
    const group = turns.get(entry.item.turnSeq) ?? [];
    group.push({ attachments: [], ...entry }); turns.set(entry.item.turnSeq, group);
  }
  return renderToStaticMarkup(createElement(Conversation, { turns: [...turns].map(([seq, entries]) => ({ seq, entries })), loadResults() { throw new Error('unexpected SSR I/O'); }, target, attachments: ssrAttachments }));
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

test('each turn shows user text literally and its last reply, folding the process before it', () => {
  const markup = conversation([
    { type: 'item', item: messageItem(0, 'user_message', '**literal** <script>unsafe()</script>') },
    { type: 'item', item: messageItem(1, 'assistant_message', 'intermediate note') },
    { type: 'tool', item: messageItem(2, 'tool_call', '{"command":"ls"}'), call: { session, turnSeq: 0, itemSeq: 2, name: 'mcp__server_x__run', argSummary: '{"command":"ls"}', resultItemSeq: null, ok: true }, result: { status: 'unknown' } },
    { type: 'item', item: messageItem(3, 'assistant_message', 'final answer') },
    { type: 'item', item: messageItem(0, 'assistant_message', 'next turn', 1) },
  ]);
  assert(markup.includes('**literal** &lt;script&gt;'));
  for (const position of ['0:0', '0:3', '1:0']) assert(markup.includes(`data-position="${position}"`));
  for (const position of ['0:1', '0:2']) assert(!markup.includes(`data-position="${position}"`));
  assert(markup.includes(labels.foldTools.replace('{n}', '1')));
  assert(markup.includes(labels.foldNotes.replace('{n}', '1')));
  assert(markup.includes('class="process-toggle" aria-expanded="false"'));
  assert.equal((markup.match(/class="assistant-message"/g) ?? []).length, 2);
  assert.equal((markup.match(/class="copy-reply"/g) ?? []).length, 2);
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

test('attachments render as image thumbnails and file cards; uncaptured ones say so without view or save', () => {
  const ref = (index, kind, mediaType, name, bytes, stored) => ({ session, turnSeq: 0, itemSeq: 0, index, kind, name, mediaType, bytes, stored, path: null, openable: false });
  const markup = conversation([{ type: 'item', item: messageItem(0, 'user_message', 'look\n[image]'), attachments: [
    ref(0, 'image', 'image/png', null, 8, true),
    ref(1, 'document', 'text/plain', 'docs/notes.txt', 2048, true),
    ref(2, 'document', 'application/pdf', 'big.pdf', 6 * 1024 * 1024, false),
  ] }]);
  assert(markup.includes('class="attachment-thumb"'));
  assert(markup.includes(`aria-label="${labels.attachmentView} ${labels.attachmentImage}"`));
  assert(markup.includes('notes.txt') && !markup.includes('docs/notes.txt'));
  assert(markup.includes('text/plain · 2.0 KB'));
  assert(markup.includes(`${labels.attachmentNotStored} · 6.0 MB`));
  assert.equal(markup.split(`aria-label="${labels.attachmentSave}"`).length - 1, 1);
  assert(!markup.includes('<dialog'));
});

test('referenced attachments show their local path with reveal, and open only when openable', () => {
  const ref = (index, name, path, openable) => ({ session, turnSeq: 0, itemSeq: 0, index, kind: 'document', name, mediaType: 'application/octet-stream', bytes: 0, stored: false, path, openable });
  const markup = conversation([{ type: 'item', item: messageItem(0, 'user_message', 'read these'), attachments: [
    ref(0, 'plan.docx', '/Users/me/Downloads/plan.docx', true),
    ref(1, 'run.command', '/Users/me/Downloads/run.command', false),
  ] }]);
  assert(markup.includes(`${labels.attachmentReference} · /Users/me/Downloads/plan.docx`));
  assert.equal(markup.split(`>${labels.attachmentReveal}<`).length - 1, 2);
  assert.equal(markup.split(`>${labels.attachmentOpen}<`).length - 1, 1);
  assert(!markup.includes(labels.attachmentNotStored));
  assert(!markup.includes(`aria-label="${labels.attachmentSave}"`));
});

test('an image-only prompt shows its attachment without an empty text line', () => {
  const markup = conversation([{ type: 'item', item: messageItem(0, 'user_message', ''), attachments: [
    { session, turnSeq: 0, itemSeq: 0, index: 0, kind: 'image', name: null, mediaType: 'image/png', bytes: 8, stored: true, path: null, openable: false },
  ] }]);
  assert(markup.includes('class="attachment-thumb"'));
  assert(!markup.includes('message-text'));
});

test('agent icons use the backend display name and render nothing for agents without a mark', () => {
  const names = new Map([['codex', 'Codex'], ['claudecode', 'Claude Code'], ['opencode', 'OpenCode'], ['grokbuild', 'Grok Build'], ['kimi', 'Kimi'], ['deepseek', 'DeepSeek Harness'], ['future', 'Future Agent']]);
  const render = agent => renderToStaticMarkup(createElement(AgentNames.Provider, { value: names }, createElement(AgentIcon, { agent })));
  for (const [agent, name] of names) if (agent !== 'future') assert.match(render(agent), new RegExp(`<img[^>]*alt="${name}"`));
  assert.equal(render('future'), '');
  assert.equal(render('unlisted'), '');
});

test('the agent list in copy comes from the backend and never names agents itself', () => {
  assert.equal(agentList([{ agent: 'a', displayName: 'Alpha' }, { agent: 'b', displayName: 'Beta' }]), 'Alpha' + labels.agentSeparator + 'Beta');
  assert.equal(agentList([]), labels.supportedAgents);
  for (const key of ['noProjects', 'welcomeNotice']) assert(labels[key].includes('{agents}') && !/Codex|Claude/.test(labels[key]));
});
