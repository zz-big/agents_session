import './shell.css';
import { useMemo } from 'react';
import type { DesktopClient } from '../bridge/desktop.ts';
import type { AgentName } from '../domain/agent.ts';
import { useClock } from '../lib/clock.ts';
import { format, labels } from '../lib/i18n.ts';
import { ProjectSection, useProjects } from '../features/projects/index.ts';
import { Reader, type AttachmentAccess } from '../features/reader/index.ts';
import { SearchDialog } from '../features/search/index.ts';
import { AgentNames, agentNameMap } from '../components/ui/AgentIcon.tsx';
import { EmptyReader } from './EmptyReader.tsx';
import { ErrorBoundary } from './NoticeStack.tsx';
import { notices } from './notices.ts';
import { useTheme, type PreferenceStorage } from './preferences.ts';
import { SettingsPanel } from './SettingsPanel.tsx';
import { useCommandKey } from './shortcuts.ts';
import { Sidebar } from './Sidebar.tsx';
import { useNavigation } from './useNavigation.ts';

const report = (cause: unknown) => { notices.push(cause); };
export function agentList(agents: readonly AgentName[]): string {
  return agents.length ? agents.map(a => a.displayName).join(labels.agentSeparator) : labels.supportedAgents;
}

export function App({ client, storage }: { client: DesktopClient; storage: PreferenceStorage }) {
  const projects = useProjects(client, report);
  const nav = useNavigation(client.summary, report);
  const [theme, setTheme] = useTheme(storage);
  const now = useClock(60_000);
  useCommandKey('k', nav.openSearch);
  const ready = projects.state.phase === 'ready' ? projects.state : null;
  const agents = ready?.agents ?? [];
  const names = useMemo(() => agentNameMap(agents), [agents]);
  const agentText = agentList(agents);
  const attachments = useMemo<AttachmentAccess>(() => ({
    load: client.attachment, save: client.saveAttachment, reveal: client.revealAttachment, open: client.openAttachment, report,
  }), [client]);
  const hasProjects = (ready?.selection.selected.length ?? 0) > 0;
  const selection = nav.selection;
  const classes = 'desktop' + (!nav.listOpen ? ' list-closed' : '') + (nav.mobileDetail ? ' show-detail' : '') + (nav.settingsOpen ? ' settings-open' : '');
  const addProject = () => { void projects.add(); };
  return <AgentNames.Provider value={names}><main className={classes}>
    <Sidebar open={nav.listOpen} onSettings={nav.openSettings} onToggle={nav.toggleSidebar} onSearch={nav.openSearch} onAddProject={addProject}>
      {projects.state.phase === 'loading' && <p className="empty" role="status">{labels.discoveringProjects}</p>}
      {projects.state.phase === 'failed' && <div className="empty" role="alert">{projects.state.error.message}<button onClick={projects.retry}>{labels.retry}</button></div>}
      {ready?.selection.selected.map(project => <ProjectSection key={project} project={project} load={client.sessions} now={now}
        selected={selection?.summary.session ?? null} onSelect={nav.select} onRemove={() => { nav.leaveProject(project); projects.remove(project); }} />)}
      {ready && !hasProjects && <p className="empty">{format(labels.noProjects, { agents: agentText })}</p>}
    </Sidebar>
    {selection ? <ErrorBoundary key={JSON.stringify([selection.summary.session, selection.position])} fallback={(error, reset) => <section className="reader empty-reader" role="alert">
        <h1>{labels.readerFailed}</h1><p className="muted">{error.message}</p><button className="primary-button" onClick={reset}>{labels.retry}</button>
      </section>}>
      <Reader summary={selection.summary} loadDetail={client.summary} loadPage={client.loadPage} loadOutline={client.outline} attachments={attachments}
        target={{ session: selection.summary.session, position: selection.position }} onBack={nav.back} />
    </ErrorBoundary> :
      <EmptyReader ready={ready !== null} hasProjects={hasProjects} agentText={agentText} onSearch={nav.openSearch} onAddProject={addProject} />}
    {nav.settingsOpen && <SettingsPanel theme={theme} onTheme={setTheme} onClose={nav.closeSettings} />}
    <SearchDialog open={nav.searchOpen} search={client.search} onOpen={target => { void nav.openHit(target); }} onClose={nav.closeSearch} />
  </main></AgentNames.Provider>;
}
