import assert from 'node:assert/strict';
import { test, before } from 'node:test';
import { build } from 'vite';
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import zhCatalog from '../../../i18n/desktop.zh-CN.json' with { type: 'json' };
import enCatalog from '../../../i18n/desktop.en.json' with { type: 'json' };

let notices, reportUncaught, labels, IntegrationList, OutboundView, RemoteAccessView, ProjectSection, Reader, App, Sidebar, Conversation, SearchDialog, AgentIcon, AgentNames, agentList, SessionInfo, TurnNav, SettingsPanel, SettingsSectionBody, ProjectFolders, EmptyReader;
before(async () => {
  await build({ configFile: false, logLevel: 'silent', build: {
    ssr: 'tests/render-entry.tsx', outDir: 'build/component-tests', emptyOutDir: true,
    rollupOptions: { output: { entryFileNames: 'render-entry.js' } },
  } });
  ({ notices, reportUncaught, labels, IntegrationList, OutboundView, RemoteAccessView, ProjectSection, Reader, App, Sidebar, Conversation, SearchDialog, AgentIcon, AgentNames, agentList, SessionInfo, TurnNav, SettingsPanel, SettingsSectionBody, ProjectFolders, EmptyReader } = await import('../../build/component-tests/render-entry.js'));
});
const session = { agent: 'example', nativeId: 'fixture' };
const summary = { session, title: '<img src="https://example.com/track" onerror="alert(1)">', cwd: '/work/example', project: '/work/example', branch: null, startedAt: null, lastActiveAt: null, turns: 0 };
const ssrOnly = async () => { throw new Error('unexpected SSR I/O'); };
const memoryStorage = (initial = {}) => {
  const values = new Map(Object.entries(initial));
  return { getItem: key => values.get(key) ?? null, setItem: (key, value) => { values.set(key, value); }, removeItem: key => { values.delete(key); } };
};

const pane = { width: 280, min: 200, max: 420, resize() {}, commit() {}, reset() {} };

test('project sections render the folder name and untrusted titles as text, and leave removing folders to settings', () => {
  const markup = renderToStaticMarkup(createElement(ProjectSection, { project: '/work/example', load: async () => ({ sessions: [], next: '' }), selected: session, now: 0, onSelect() {} }));
  assert(markup.includes('>example<'));
  assert(!markup.includes(labels.removeProject));
  assert(!markup.includes('<script'));
});

test('reader header escapes untrusted metadata before any message request', () => {
  let reads = 0;
  const markup = renderToStaticMarkup(createElement(Reader, { infoPane: pane, summary, loadDetail: ssrOnly, loadPage: async () => { reads++; throw new Error('unexpected SSR I/O'); }, target: null }));
  assert.equal(reads, 0);
  assert(markup.includes('&lt;img'));
  assert(!markup.includes('<img src="https://'));
  assert(markup.includes('aria-expanded="false"'));
});

test('reader header shows only the session title, not its project or branch', () => {
  const markup = renderToStaticMarkup(createElement(Reader, { infoPane: pane, summary: { ...summary, title: 'Plain title', branch: 'feature-x' }, loadDetail: ssrOnly, loadPage: ssrOnly, target: null }));
  const header = markup.slice(markup.indexOf('<header'), markup.indexOf('</header>'));
  assert(header.includes('>Plain title</h1>'));
  assert(!header.includes('feature-x') && !header.includes('example'));
});

test('session info shows the read command and compact token counts once the detail is ready', () => {
  const detail = { ...summary, agentVersion: '1.2.3', models: ['model-a'], inputTokens: 1500, outputTokens: 20, cacheRead: 2_500_000 };
  const markup = renderToStaticMarkup(createElement(SessionInfo, { pane, summary, detail: { phase: 'ready', value: detail }, process: false, onProcess() {}, onClose() {} }));
  assert(markup.includes('asx read example/fixture'));
  assert(markup.includes('1.5k / 20'));
  assert(markup.includes('2.5M'));
  assert(markup.includes('model-a'));
});

test('session info keeps summary rows and shows the detail failure', () => {
  const markup = renderToStaticMarkup(createElement(SessionInfo, { pane, summary, detail: { phase: 'failed', error: new Error('detail unavailable') }, process: false, onProcess() {}, onClose() {} }));
  assert(markup.includes('/work/example'));
  assert(markup.includes('detail unavailable'));
  assert(!markup.includes(labels.models));
});

test('turn navigation marks only the active turn and is absent for a single turn', () => {
  const frame = { current: null }, scroller = { current: null };
  const turns = [{ seq: 0, prompt: 'first' }, { seq: 1, prompt: 'second' }];
  const markup = renderToStaticMarkup(createElement(TurnNav, { turns, active: 1, frame, scroller, onJump() {} }));
  assert.equal(markup.match(/aria-current="location"/g)?.length, 1);
  assert(/aria-current="location" aria-label="2 second"/.test(markup));
  assert.equal(renderToStaticMarkup(createElement(TurnNav, { turns: turns.slice(0, 1), active: 0, frame, scroller, onJump() {} })), '');
});

test('application shell offers folder selection and search without a candidate list', () => {
  const markup = renderToStaticMarkup(createElement(App, { client: {
    agents: ssrOnly, projects: ssrOnly, selectProjects: ssrOnly, chooseFolder: ssrOnly,
    sessions: async () => ({ sessions: [], next: '' }), summary: ssrOnly,
    search: async () => ({ hits: [], next: '' }), loadPage: ssrOnly, machines: ssrOnly, on() { return this; },
  }, storage: memoryStorage({ 'asx.theme': 'dark' }) }));
  const sidebar = markup.match(/<aside[^>]*id="app-sidebar"[^>]*>([\s\S]*?)<\/aside>/)?.[1];
  assert(sidebar);
  assert(sidebar.includes(labels.addProject));
  assert(sidebar.includes(labels.search));
  assert(/<button class="settings-trigger"[^>]*>/.test(sidebar));
  assert(!markup.includes('settings-panel'));
  assert(markup.includes('class="search-dialog"'));
  assert(!markup.includes('type="checkbox"'));
});

test('application shell lays out the sidebar at its saved width with a handle to resize it', () => {
  const markup = renderToStaticMarkup(createElement(App, { client: {
    agents: ssrOnly, projects: ssrOnly, selectProjects: ssrOnly, chooseFolder: ssrOnly,
    sessions: async () => ({ sessions: [], next: '' }), summary: ssrOnly,
    search: async () => ({ hits: [], next: '' }), loadPage: ssrOnly, machines: ssrOnly, on() { return this; },
  }, storage: memoryStorage({ 'asx.sidebarWidth': '320' }) }));
  assert(/<main class="desktop"[^>]*style="--sidebar-width:320px"/.test(markup));
  assert(new RegExp(`role="separator"[^>]*aria-label="${labels.resizeSidebar}"[^>]*aria-valuenow="320"`).test(markup));
});

const settingsProps = { theme: 'dark', onTheme() {}, language: 'en', onLanguage() {}, onClose() {}, projects: createElement('p', null, 'folder slot'), integrations: createElement('p', null, 'integration slot'), remote: createElement('p', null, 'remote slot') };

test('settings page lists its sections beside the content, with a way back and general selected first', () => {
  const markup = renderToStaticMarkup(createElement(SettingsPanel, settingsProps));
  assert(markup.includes(`<span>${labels.back}</span></button>`) && markup.includes('class="settings-back"'));
  const nav = markup.slice(markup.indexOf('<nav'), markup.indexOf('</nav>'));
  const order = [labels.general, labels.projects, labels.integrations, labels.remoteAccess, labels.about].map(text => nav.indexOf(`<span>${text}</span>`));
  assert(order.every((at, i) => at > 0 && (i === 0 || at > order[i - 1])), `nav order ${order}`);
  assert.equal(nav.match(/aria-current="page"/g)?.length, 1);
  assert(/aria-current="page"><svg[^]*?<span>[^<]*<\/span>/.exec(nav)[0].includes(labels.general));
  assert(markup.includes(`>${labels.general}</h1>`));
  assert(!markup.includes('folder slot') && !markup.includes('integration slot'));
});

test('general settings offer the language and the theme each as one radio group, system first', () => {
  const markup = renderToStaticMarkup(createElement(SettingsPanel, settingsProps));
  assert.deepEqual([...markup.matchAll(/<input[^>]*name="language"[^>]*>/g)].map(m => /value="([^"]+)"/.exec(m[0])[1]), ['system', 'zh-CN', 'en']);
  assert(/<input(?=[^>]*name="language")(?=[^>]*value="en")(?=[^>]*checked="")[^>]*>/.test(markup));
  assert.equal(markup.match(/type="radio" name="theme"/g)?.length, 3);
  assert(/<input(?=[^>]*name="theme")(?=[^>]*value="dark")(?=[^>]*checked="")[^>]*>/.test(markup));
  assert.equal(markup.match(/checked=""/g)?.length, 2);
});

test('the other settings sections show their own content', () => {
  const render = section => renderToStaticMarkup(createElement(SettingsSectionBody, { ...settingsProps, section }));
  assert(render('projects').includes('folder slot'));
  assert(render('integrations').includes('integration slot'));
  assert(render('about').includes(labels.localOnly));
  assert(render('about').includes(`>${labels.about}</h1>`));
});

test('agent integrations show each skill path, label only states that need attention, and never act on folders asx did not write', () => {
  const skill = (agent, state) => ({ agent, displayName: agent.toUpperCase(), state, path: `/Users/me/.${agent}/skills/asx` });
  const value = { command: { state: 'installed', path: '/Users/me/.local/bin/asx' }, skills: [
    skill('alpha', 'absent'), skill('beta', 'installed'), skill('gamma', 'outdated'), skill('delta', 'foreign'), skill('epsilon', 'unsupported'),
  ] };
  const markup = renderToStaticMarkup(createElement(IntegrationList, { state: { phase: 'ready', value, busy: null, error: null }, onApply() {}, onRetry() {} }));
  const row = name => markup.slice(markup.indexOf(`>${name}<`), markup.indexOf('</li>', markup.indexOf(`>${name}<`)));
  const buttons = name => [...row(name).matchAll(/<button[^>]*>([^<]*)<\/button>/g)].map(m => m[1]);
  assert.deepEqual(buttons(labels.command), []);
  assert.deepEqual(buttons('ALPHA'), [labels.install]);
  assert.deepEqual(buttons('BETA'), [labels.remove]);
  assert.deepEqual(buttons('GAMMA'), [labels.update, labels.remove]);
  assert.deepEqual(buttons('DELTA'), []);
  assert.deepEqual(buttons('EPSILON'), []);
  assert(row('BETA').includes('/Users/me/.beta/skills/asx') && !row('BETA').includes('integration-note') && !row(labels.command).includes('integration-note'));
  assert(!row('ALPHA').includes('integration-note') && !row('GAMMA').includes('integration-note') && row('DELTA').includes(labels.foreignSkill) && row('EPSILON').includes(labels.skillUnsupported));
  assert(row(labels.command).includes('/Users/me/.local/bin/asx'));
});

test('agent integrations disable every action while one runs, and the command row only shows where the command lives', () => {
  const value = { command: { state: 'absent', path: '/Users/me/.local/bin/asx' }, skills: [{ agent: 'alpha', displayName: 'ALPHA', state: 'absent', path: '/Users/me/.alpha/skills/asx' }, { agent: 'beta', displayName: 'BETA', state: 'installed', path: '/Users/me/.beta/skills/asx' }] };
  const busy = renderToStaticMarkup(createElement(IntegrationList, { state: { phase: 'ready', value, busy: 'installSkill:alpha', error: new Error('install failed') }, onApply() {}, onRetry() {} }));
  assert.equal(busy.match(/disabled="" aria-busy="true"/g)?.length, 1);
  assert.equal(busy.match(/disabled="" aria-busy="false"/g)?.length, 1);
  assert(busy.includes('install failed'));
  const command = busy.slice(busy.indexOf(`>${labels.command}<`), busy.indexOf('</li>', busy.indexOf(`>${labels.command}<`)));
  assert(command.includes('/Users/me/.local/bin/asx') && !command.includes('<button'));
});

test('connected folders list each folder with its path and a remove control, plus an add control', () => {
  const state = { phase: 'ready', selection: { selected: ['/work/team/alpha', '/work/beta'] }, agents: [] };
  const markup = renderToStaticMarkup(createElement(ProjectFolders, { state, onAdd() {}, onRemove() {}, onRetry() {} }));
  assert.equal(markup.match(/class="list-row"/g)?.length, 2);
  assert(markup.includes('>alpha<') && markup.includes('/work/team/alpha'));
  assert(markup.includes(`aria-label="${labels.removeProject} beta"`));
  assert(/<button class="folder-add">/.test(markup));
});

test('connected folders explain an empty list, keep adding disabled until loaded, and offer retry on failure', () => {
  const render = state => renderToStaticMarkup(createElement(ProjectFolders, { state, onAdd() {}, onRemove() {}, onRetry() {} }));
  assert(render({ phase: 'ready', selection: { selected: [] }, agents: [] }).includes(labels.noProjects));
  assert(/<button class="folder-add" disabled="">/.test(render({ phase: 'loading' })));
  const failed = render({ phase: 'failed', error: new Error('projects unavailable') });
  assert(failed.includes('projects unavailable') && failed.includes(labels.retry));
});

test('closing the sidebar keeps an expand control', () => {
  const markup = renderToStaticMarkup(createElement(Sidebar, { pane,
    open: false, onSettings() {}, onToggle() {}, onSearch() {}, onAddProject() {}, children: 'projects',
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
function conversation(entries, target = null, attachments = ssrAttachments) {
  const turns = new Map();
  for (const entry of entries) {
    const group = turns.get(entry.item.turnSeq) ?? [];
    group.push({ attachments: [], ...entry }); turns.set(entry.item.turnSeq, group);
  }
  return renderToStaticMarkup(createElement(Conversation, { turns: [...turns].map(([seq, entries]) => ({ seq, entries })), loadResults() { throw new Error('unexpected SSR I/O'); }, target, attachments }));
}

test('history renders committed Markdown, GFM and syntax highlighting', () => {
  const markup = conversation([{ type: 'item', item: messageItem(0, 'assistant_message', '# Heading\n\n**strong** and `inline`\n\n- first\n- second\n\n| Name | Value |\n| --- | --- |\n| A | B |\n\n```js\nconst value = 42;\n```') }]);
  assert(markup.includes('<h1>Heading</h1>'));
  assert(markup.includes('<strong>strong</strong>'));
  assert(markup.includes('<li>first</li>'));
  assert(markup.includes('<table>'));
  assert(markup.includes('hljs-keyword'));
  assert(markup.includes('class="code-header"'));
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

test('history Markdown never mounts raw HTML, local images or remote trackers', () => {
  const markup = conversation([{ type: 'item', item: messageItem(0, 'assistant_message', '<script>alert(1)</script>\n\n<img src="https://example.com/raw" onerror="alert(1)">\n\n![tracker](https://example.com/track)\n\n![local](file:///tmp/private.png)\n\n[bad](javascript:alert%281%29)\n\n[local](file:///tmp/private)\n\n[good](https://example.com/docs)') }]);
  assert(!markup.includes('<script'));
  assert(!markup.includes('<img'));
  assert(!markup.includes('onerror='));
  assert(!markup.includes('href="javascript:'));
  assert(!markup.includes('href="file:'));
  assert(markup.includes('href="https://example.com/docs"'));
  assert(markup.includes('rel="noopener noreferrer"'));
});

test('targeted tool result opens an accessible disclosure without losing its original position', () => {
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

test('reasoning and unlinked results remain distinct and searchable through expanded disclosures', () => {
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
  assert(markup.includes(`aria-label="${labels.attachmentView} ${labels.image}"`));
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
  const elsewhere = conversation([{ type: 'item', item: messageItem(0, 'user_message', 'read these'), attachments: [ref(0, 'plan.docx', '/Users/me/Downloads/plan.docx', true)] }], null, { ...ssrAttachments, reveal: null, open: null });
  assert(elsewhere.includes('/Users/me/Downloads/plan.docx'));
  assert(!elsewhere.includes(`>${labels.attachmentReveal}<`) && !elsewhere.includes(`>${labels.attachmentOpen}<`));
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
  assert(labels.welcomeNotice.includes('{agents}'));
  for (const catalog of [zhCatalog, enCatalog]) assert(!/Codex|Claude|OpenCode|Grok|Kimi|DeepSeek/.test(JSON.stringify(catalog)));
});

test('the empty reader names the add-folder action once when there are no projects, and titles the pick prompt otherwise', () => {
  const render = hasProjects => renderToStaticMarkup(createElement(EmptyReader, { ready: true, hasProjects, agentText: 'Alpha', onSearch() {}, onAddProject() {} }));
  const none = render(false);
  assert.equal(none.split(labels.addProject).length - 1, 1);
  assert(!none.includes('<h1'));
  assert(render(true).includes(`<h1>${labels.pickSession}</h1>`));
});

const html = text => text.replaceAll('&', '&amp;').replaceAll('"', '&quot;').replaceAll("'", '&#x27;');

test('access to this Mac is one switch whose line says what it waits for, and the bare address once on', () => {
  const base = { loginUrl: '', stalled: false, address: '', error: '', devices: [] };
  const render = value => renderToStaticMarkup(createElement(RemoteAccessView, { state: { phase: 'ready', value, busy: null, error: null }, now: 0, onApply() {}, onRetry() {} }));
  const off = render({ ...base, state: 'off' });
  assert(off.includes('role="switch" aria-checked="false"') && off.includes(labels.remoteAllowAccess) && !off.includes('<small') && !off.includes(labels.remoteForget));
  const login = render({ ...base, state: 'login', loginUrl: 'https://login.example.com/a' });
  assert(login.includes(labels.remoteNeedsLogin) && login.includes(`>${labels.remoteSignIn}<`) && login.includes('aria-checked="true"') && !login.includes('https://login.example.com/a'));
  const stuck = render({ ...base, state: 'login', stalled: true });
  assert(stuck.includes(html(labels.remoteCannotConnect)) && !stuck.includes(`>${labels.remoteSignIn}<`));
  const running = render({ ...base, state: 'running', address: 'asx-mac.example.ts.net' });
  assert(running.includes('<small role="status">asx-mac.example.ts.net</small>') && running.includes(labels.remoteForget) && !running.includes('<code>'));
});

test('devices that came to this Mac sit under the switch, waiting ones first, with their account, any waiting or blocked status, visit and actions', () => {
  const now = Date.parse('2026-01-02T03:10:00Z');
  const device = (id, name, status) => ({ id, name, user: `${name}@example.com`, lastSeen: '2026-01-02T03:04:05Z', status });
  const value = { state: 'running', loginUrl: '', stalled: false, address: 'h', error: '',
    devices: [device('n1', 'laptop', 'own'), device('n2', 'guest-box', 'waiting'), device('n3', 'work-box', 'allowed'), device('n4', 'old-box', 'blocked')] };
  const markup = renderToStaticMarkup(createElement(RemoteAccessView, { state: { phase: 'ready', value, busy: 'allow:n2', error: null }, now, onApply() {}, onRetry() {} }));
  const rows = markup.split('<li class="list-row remote-device ').slice(1);
  const has = (row, ...texts) => texts.every(t => row.includes(t));
  assert(has(rows[0], 'guest-box', labels.remoteStatusWaiting, 'guest-box@example.com', labels.remoteAllow, labels.remoteBlock), 'waiting devices come first');
  assert(has(rows[1], 'laptop', labels.remoteBlock) && rows[1].includes('<small><time') && !rows[1].includes('laptop@example.com') && !rows[1].includes(`>${labels.remoteAllow}<`), 'own devices show only when they came');
  assert(has(rows[2], 'work-box', '<small>work-box@example.com · <time', labels.remoteBlock), 'allowed devices show their account and when they came');
  assert(has(rows[3], 'old-box', labels.remoteStatusBlocked, labels.remoteAllow) && !rows[3].includes(`>${labels.remoteBlock}<`));
  assert(rows.every(row => row.includes(labels.time.minutes.replace('{n}', '5'))));
  assert.equal(markup.match(/aria-busy="true"/g)?.length, 1);
  const off = renderToStaticMarkup(createElement(RemoteAccessView, { state: { phase: 'ready', value: { ...value, state: 'off', address: '' }, busy: null, error: null }, now, onApply() {}, onRetry() {} }));
  assert(off.includes('old-box') && off.includes('aria-checked="false"'), 'devices stay manageable while access is off');
});

test('other computers show whether they answer, offer found ones to add, and hint at discovery while access is off', () => {
  const props = { hosts: { phase: 'ready', value: ['asx-studio', 'asx-imac'] }, found: { phase: 'ready', value: ['asx-box'] }, discovering: true, name: '', busy: null, problem: null, onName() {}, onAdd() {}, onRemove() {},
    probes: new Map([['asx-studio', { online: true, sessions: 1204, problem: '', error: '' }], ['asx-imac', { online: false, sessions: 0, problem: 'noAnswer', error: 'asx-imac does not answer' }]]) };
  const markup = renderToStaticMarkup(createElement(OutboundView, props));
  assert(markup.includes(labels.machineOnline.replace('{sessions}', (1204).toLocaleString())) && markup.includes(`>${labels.machineOffline}<`));
  assert(markup.includes('asx-box') && markup.includes(labels.machinesFound) && !markup.includes(labels.machinesFoundHint));
  assert.equal(markup.split(`>${labels.machineRemove}<`).length - 1, 2);
  const quiet = renderToStaticMarkup(createElement(OutboundView, { ...props, hosts: { phase: 'ready', value: [] }, found: { phase: 'ready', value: [] }, discovering: false, problem: labels.addNotServing }));
  assert(quiet.includes(labels.noMachines) && quiet.includes(labels.machinesFoundHint) && quiet.includes(html(labels.addNotServing)));
});

test('a call the app gave up on does not raise a notice when it fails later, while other uncaught failures do', () => {
  const target = new EventTarget();
  reportUncaught(target);
  const reject = reason => { const event = new Event('unhandledrejection'); event.reason = reason; target.dispatchEvent(event); };
  const before = notices.snapshot().length;
  const abandoned = new Error('Unhandled rejection in cancelled promise. Reason: context canceled');
  abandoned.name = 'CancelledRejectionError';
  reject(abandoned);
  assert.equal(notices.snapshot().length, before);
  reject(new Error('desktop: list failed'));
  assert.equal(notices.snapshot().at(-1).message, 'desktop: list failed');
});
