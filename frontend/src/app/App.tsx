import './shell.css';
import { useEffect, useMemo, useState } from 'react';
import type { DesktopClient } from '../bridge/desktop.ts';
import type { AgentName } from '../domain/agent.ts';
import { useClock } from '../lib/clock.ts';
import { labels } from '../lib/i18n.ts';
import { ProjectFolders, ProjectSection, useMachineProjects, useProjects } from '../features/projects/index.ts';
import { Reader, type AttachmentAccess } from '../features/reader/index.ts';
import { SearchDialog } from '../features/search/index.ts';
import { AgentIntegrations } from '../features/integrations/index.ts';
import { AboutSection } from '../features/about/index.ts';
import { UninstallSection } from '../features/uninstall/index.ts';
import { knownMachine, machineErrorExplainer, MachinePicker, RemoteSettings, useMachines } from '../features/remote/index.ts';
import { AgentNames, agentNameMap } from '../components/ui/AgentIcon.tsx';
import { ErrorExplain, ErrorText, PlainError } from '../components/ui/ErrorText.tsx';
import { widthVariable } from '../components/ui/ResizeHandle.tsx';
import { EmptyReader } from './EmptyReader.tsx';
import { ErrorBoundary } from './NoticeStack.tsx';
import { notices } from './notices.ts';
import { changeLanguage, infoPane, readLanguage, sidebarPane, usePaneWidth, useTheme, type PreferenceStorage } from './preferences.ts';
import { SettingsPanel } from './SettingsPanel.tsx';
import { useCommandKey } from './shortcuts.ts';
import { Sidebar } from './Sidebar.tsx';
import { useNavigation } from './useNavigation.ts';

const report = (cause: unknown) => { notices.push(cause); };
function agentList(agents: readonly AgentName[]): string {
  return agents.length ? agents.map(a => a.displayName).join(labels.agentSeparator) : labels.supportedAgents;
}

export function App({ client, storage, reload, settingsAtStart = false }: { client: DesktopClient; storage: PreferenceStorage; reload: () => void; settingsAtStart?: boolean }) {
  const projects = useProjects(client, report);
  const machines = useMachines(client);
  const [chosen, choose] = useState('');
  const machine = knownMachine(machines.list.phase === 'ready' ? machines.list.value : null, chosen);
  const view = useMemo(() => client.on(machine), [client, machine]);
  const local = machine === '';
  const elsewhere = useMachineProjects(local ? null : view.projects);
  const explain = useMemo(() => local ? PlainError : machineErrorExplainer(machine, (host, signal) => client.probeMachine(host, signal)), [client, machine, local]);
  const nav = useNavigation(machine, view.summary, report, settingsAtStart);
  useEffect(() => nav.leaveMachine(), [machine]);
  const [theme, setTheme] = useTheme(storage);
  const sidebar = usePaneWidth(storage, sidebarPane), info = usePaneWidth(storage, infoPane);
  const now = useClock(60_000);
  useCommandKey('k', nav.openSearch);
  const ready = projects.state.phase === 'ready' ? projects.state : null;
  const agents = ready?.agents ?? [];
  const names = useMemo(() => agentNameMap(agents), [agents]);
  const agentText = agentList(agents);
  const attachments = useMemo<AttachmentAccess>(() => ({
    load: view.attachment, save: view.saveAttachment, reveal: local ? view.revealAttachment : null, open: local ? view.openAttachment : null, report,
  }), [view, local]);
  const shown = elsewhere.state ?? (projects.state.phase === 'ready' ? { phase: 'ready', value: projects.state.selection } as const : projects.state);
  const retryShown = elsewhere.state ? elsewhere.retry : projects.retry;
  const shownProjects = shown.phase === 'ready' ? shown.value.selected : null;
  const hasProjects = (shownProjects?.length ?? 0) > 0;
  const selection = nav.selection;
  const classes = 'desktop' + (!nav.listOpen ? ' list-closed' : '') + (nav.settingsOpen ? ' settings-open' : '');
  const addProject = () => { void projects.add(); };
  const addHere = local ? addProject : null;
  const removeProject = (path: string) => { nav.leaveProject(path); projects.remove(path); };
  return <AgentNames.Provider value={names}><ErrorExplain.Provider value={explain}><main className={classes} style={widthVariable('--sidebar-width', sidebar)}>
    <Sidebar open={nav.listOpen} pane={sidebar} onSettings={nav.openSettings} onToggle={nav.toggleSidebar} onSearch={nav.openSearch} onAddProject={addHere}
      machine={<MachinePicker machines={machines} machine={machine} onChoose={choose} />}>
      {shown.phase === 'loading' && <p className="empty" role="status">{labels.loading}</p>}
      {shown.phase === 'failed' && <div className="empty" role="alert"><ErrorText error={shown.error} /><button onClick={retryShown}>{labels.retry}</button></div>}
      {shownProjects?.map(project => <ProjectSection key={`${machine}\n${project}`} project={project} load={view.sessions} now={now}
        selected={selection?.summary.session ?? null} onSelect={nav.select} />)}
      {shownProjects && !hasProjects && <p className="empty">{labels.noProjects}</p>}
    </Sidebar>
    {selection ? <ErrorBoundary key={JSON.stringify([machine, selection.summary.session, selection.position])} fallback={(error, reset) => <section className="reader empty-reader" role="alert">
        <h1>{labels.readerFailed}</h1><p className="muted">{error.message}</p><button className="primary-button" onClick={reset}>{labels.retry}</button>
      </section>}>
      <Reader summary={selection.summary} loadDetail={view.summary} loadPage={view.loadPage} loadOutline={view.outline} attachments={attachments} infoPane={info}
        target={{ session: selection.summary.session, position: selection.position }} />
    </ErrorBoundary> :
      <EmptyReader ready={shownProjects !== null} hasProjects={hasProjects} agentText={agentText} onSearch={nav.openSearch} onAddProject={addHere} />}
    {nav.settingsOpen && <SettingsPanel theme={theme} onTheme={setTheme} onClose={nav.closeSettings}
      language={readLanguage(storage)} onLanguage={language => changeLanguage(storage, language, reload)}
      integrations={<AgentIntegrations gateway={client} />}
      uninstall={<UninstallSection gateway={client} />}
      about={<AboutSection gateway={client} />}
      remote={<RemoteSettings gateway={client} machines={machines} />}
      projects={<ProjectFolders state={projects.state} onAdd={addProject} onRemove={removeProject} onRetry={projects.retry} />} />}
    <SearchDialog key={machine} open={nav.searchOpen} search={view.search} onOpen={target => { void nav.openHit(target); }} onClose={nav.closeSearch} />
  </main></ErrorExplain.Provider></AgentNames.Provider>;
}
