import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { AttachmentAccess } from '../features/sessions/attachments.ts';
import labels from '../../../i18n/desktop.zh-CN.json' with { type: 'json' };
import type { DesktopClient } from '../bridge/desktop.ts';
import type { ProjectSelection } from '../features/projects/projects.ts';
import { ProjectSection } from '../features/sessions/ProjectSection.tsx';
import { ErrorBoundary } from './NoticeStack.tsx';
import { notices } from './notices.ts';
import { Reader } from '../features/sessions/Reader.tsx';
import type { SessionSummary } from '../features/sessions/browser.ts';
import { SearchDialog } from '../features/search/SearchDialog.tsx';
import type { SearchTarget } from '../features/search/search.ts';
import { Icon } from '../components/ui/Icon.tsx';
import { AgentNames, agentNameMap, type AgentName } from '../components/ui/AgentIcon.tsx';
import { Sidebar, type Theme } from './Sidebar.tsx';

type Projects = { phase: 'loading' } | { phase: 'ready'; snapshot: ProjectSelection; agents: readonly AgentName[] } | { phase: 'failed'; error: Error };
type Selection = { summary: SessionSummary; position: SearchTarget['position'] };
const failure = (cause: unknown) => cause instanceof Error ? cause : new Error(String(cause));
export function agentList(agents: readonly AgentName[]): string {
  return agents.length ? agents.map(a => a.displayName).join(labels.agentSeparator) : labels.supportedAgents;
}

function useClock(intervalMs: number) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => { const timer = setInterval(() => setNow(Date.now()), intervalMs); return () => clearInterval(timer); }, [intervalMs]);
  return now;
}

export function App({ client }: { client: DesktopClient }) {
  const [selection, setSelection] = useState<Selection | null>(null);
  const [projects, setProjects] = useState<Projects>({ phase: 'loading' });
  const [searchOpen, setSearchOpen] = useState(false);
  const [listOpen, setListOpen] = useState(true), [mobileDetail, setMobileDetail] = useState(false);
  const [theme, setTheme] = useState<Theme>('system');
  const lifetime = useRef(new AbortController()), opening = useRef(new AbortController());
  const snapshot = projects.phase === 'ready' ? projects.snapshot : null;
  const agents = projects.phase === 'ready' ? projects.agents : null;
  const names = useMemo(() => agentNameMap(agents ?? []), [agents]);
  const agentText = agentList(agents ?? []);
  const now = useClock(60_000);
  const loadSessions = useCallback((project: string, cursor: string, signal: AbortSignal) => client.sessions(project, cursor, signal), [client]);
  const attachments = useMemo<AttachmentAccess>(() => ({
    load: client.attachment, save: client.saveAttachment, reveal: client.revealAttachment, open: client.openAttachment, report: cause => notices.push(failure(cause)),
  }), [client]);
  const loadDetail = useCallback((key: SessionSummary['session'], signal: AbortSignal) => client.summary(key, signal), [client]);

  async function discover(signal: AbortSignal) {
    setProjects({ phase: 'loading' });
    try {
      const [value, agents] = await Promise.all([client.projects(signal), client.agents(signal)]);
      if (!signal.aborted) setProjects({ phase: 'ready', snapshot: value, agents });
    } catch (cause) { if (!signal.aborted) setProjects({ phase: 'failed', error: failure(cause) }); }
  }
  useEffect(() => {
    const controller = new AbortController(); lifetime.current = controller; void discover(controller.signal);
    const keydown = (event: KeyboardEvent) => {
      if (!event.isComposing && (event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') { event.preventDefault(); setSearchOpen(true); }
    };
    window.addEventListener('keydown', keydown);
    return () => { controller.abort(); opening.current.abort(); window.removeEventListener('keydown', keydown); };
  }, [client]);
  async function changeProjects(paths: readonly string[]) {
    try { const value = await client.selectProjects(paths, lifetime.current.signal); setProjects({ phase: 'ready', snapshot: value, agents: agents ?? [] }); }
    catch (cause) { if (!lifetime.current.signal.aborted) notices.push(failure(cause)); }
  }
  async function addProject() {
    try {
      const path = await client.chooseFolder(lifetime.current.signal);
      if (path && snapshot && !snapshot.selected.includes(path)) await changeProjects([...snapshot.selected, path]);
    } catch (cause) { if (!lifetime.current.signal.aborted) notices.push(failure(cause)); }
  }
  function removeProject(path: string) {
    if (!snapshot) return;
    if (selection?.summary.project === path) setSelection(null);
    void changeProjects(snapshot.selected.filter(candidate => candidate !== path));
  }
  function select(summary: SessionSummary) { opening.current.abort(); setSelection({ summary, position: null }); setMobileDetail(true); }
  async function openHit(target: SearchTarget) {
    opening.current.abort(); opening.current = new AbortController(); const signal = opening.current.signal;
    setSearchOpen(false);
    try {
      const summary = await client.summary(target.session, signal);
      if (!signal.aborted) { setSelection({ summary, position: target.position }); setMobileDetail(true); }
    } catch (cause) { if (!signal.aborted) notices.push(failure(cause)); }
  }
  function toggleSidebar(open: boolean) { setListOpen(open); if (open) setMobileDetail(false); }
  const target = selection ? { session: selection.summary.session, position: selection.position } : null;
  const classes = 'desktop' + (!listOpen ? ' list-closed' : '') + (mobileDetail ? ' show-detail' : '');
  const hasProjects = (snapshot?.selected.length ?? 0) > 0;
  return <AgentNames.Provider value={names}><main className={classes} data-theme={theme} style={{ colorScheme: theme === 'system' ? 'light dark' : theme }}>
    <Sidebar open={listOpen} theme={theme} onTheme={setTheme} onToggle={toggleSidebar} onSearch={() => setSearchOpen(true)} onAddProject={() => { void addProject(); }}>
      {projects.phase === 'loading' && <p className="empty" role="status">{labels.discoveringProjects}</p>}
      {projects.phase === 'failed' && <div className="empty" role="alert">{projects.error.message}<button onClick={() => { void discover(lifetime.current.signal); }}>{labels.retry}</button></div>}
      {snapshot && snapshot.selected.map(project => <ProjectSection key={project} project={project} load={loadSessions} now={now}
        selected={selection?.summary.session ?? null} onSelect={select} onRemove={() => removeProject(project)} />)}
      {snapshot && !hasProjects && <p className="empty">{labels.noProjects.replace('{agents}', agentText)}</p>}
    </Sidebar>
    {selection ? <ErrorBoundary key={JSON.stringify([selection.summary.session, selection.position])} fallback={(error, reset) => <section className="reader empty-reader" role="alert">
        <h1>{labels.readerFailed}</h1><p className="muted">{error.message}</p><button className="primary-button" onClick={reset}>{labels.retry}</button>
      </section>}>
      <Reader summary={selection.summary} loadDetail={loadDetail} loadPage={client.loadPage} loadOutline={client.outline} attachments={attachments} target={target} onBack={() => setMobileDetail(false)} />
    </ErrorBoundary> :
      projects.phase !== 'ready' ? <section className="reader empty-reader" /> : <section className="reader empty-reader">
        <h1>{hasProjects ? labels.pickSession : labels.welcome}</h1>
        <p className="muted">{hasProjects ? labels.pickSessionNotice : labels.welcomeNotice.replace('{agents}', agentText)}</p>
        {hasProjects ? <button className="primary-button" onClick={() => setSearchOpen(true)}><Icon name="search" />{labels.search}</button> :
          <button className="primary-button" onClick={() => { void addProject(); }}><Icon name="folderPlus" />{labels.addProject}</button>}
      </section>}
    <SearchDialog open={searchOpen} search={client.search} onOpen={target => { void openHit(target); }} onClose={() => setSearchOpen(false)} />
  </main></AgentNames.Provider>;
}
