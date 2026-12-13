import { useEffect, useRef, useState } from 'react';
import labels from '../../../i18n/desktop.zh-CN.json' with { type: 'json' };
import type { DesktopClient } from '../bridge/desktop.ts';
import type { ProjectSnapshot } from '../features/projects/projects.ts';
import { ProjectPicker } from '../features/projects/ProjectPicker.tsx';
import { SessionBrowser } from '../features/sessions/SessionBrowser.tsx';
import { Reader } from '../features/sessions/Reader.tsx';
import { sessionIdentity, type SessionSummary } from '../features/sessions/browser.ts';
import { useSessionBrowser } from '../features/sessions/useSessionBrowser.ts';
import { SearchPanel } from '../features/search/SearchPanel.tsx';
import type { SearchTarget } from '../features/search/search.ts';
import { Sidebar, type Theme } from './Sidebar.tsx';

type Projects = { phase: 'loading' } | { phase: 'ready'; snapshot: ProjectSnapshot } | { phase: 'failed'; error: Error };
type Selection = { summary: SessionSummary; position: SearchTarget['position'] };

export function App({ client }: { client: DesktopClient }) {
  const [selection, setSelection] = useState<Selection | null>(null);
  const [projects, setProjects] = useState<Projects>({ phase: 'loading' });
  const [page, setPage] = useState<'sessions' | 'search'>('sessions');
  const [listOpen, setListOpen] = useState(true), [mobileDetail, setMobileDetail] = useState(false);
  const [theme, setTheme] = useState<Theme>('system'), [pickerOpen, setPickerOpen] = useState(false);
  const [openError, setOpenError] = useState<Error | null>(null);
  const lifetime = useRef(new AbortController()), opening = useRef(new AbortController());
  const snapshot = projects.phase === 'ready' ? projects.snapshot : null;
  const browser = useSessionBrowser(client.sessions, snapshot?.selected ?? []);

  async function discover(signal: AbortSignal) {
    setProjects({ phase: 'loading' });
    try {
      const snapshot = await client.projects(signal);
      if (!signal.aborted) { setProjects({ phase: 'ready', snapshot }); if (snapshot.selected.length === 0) setPickerOpen(true); }
    } catch (cause) { if (!signal.aborted) setProjects({ phase: 'failed', error: cause instanceof Error ? cause : new Error(String(cause)) }); }
  }
  useEffect(() => {
    const controller = new AbortController(); lifetime.current = controller; void discover(controller.signal);
    const keydown = (event: KeyboardEvent) => {
      if (!event.isComposing && (event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault(); setPage('search'); setListOpen(true); setMobileDetail(false);
      }
    };
    window.addEventListener('keydown', keydown);
    return () => { controller.abort(); opening.current.abort(); window.removeEventListener('keydown', keydown); };
  }, [client]);
  function select(summary: SessionSummary) { opening.current.abort(); setOpenError(null); setSelection({ summary, position: null }); setMobileDetail(true); }
  async function openHit(target: SearchTarget) {
    opening.current.abort(); opening.current = new AbortController(); const signal = opening.current.signal;
    setOpenError(null);
    try {
      const known = browser.state.sessions.find(summary => sessionIdentity(summary.session) === sessionIdentity(target.session));
      const summary = known ?? await client.summary(target.session, signal);
      if (!signal.aborted) { setSelection({ summary, position: target.position }); setMobileDetail(true); }
    } catch (cause) { if (!signal.aborted) setOpenError(cause instanceof Error ? cause : new Error(String(cause))); }
  }
  function openSearch() { setPage('search'); setListOpen(true); setMobileDetail(false); }
  function toggleSidebar(open: boolean) { setListOpen(open); if (open) setMobileDetail(false); }
  function changed(snapshot: ProjectSnapshot) {
    setProjects({ phase: 'ready', snapshot }); setPage('sessions'); setListOpen(true); setMobileDetail(false); browser.refresh();
  }
  const target = selection ? { session: selection.summary.session, position: selection.position } : null;
  const classes = 'desktop' + (!listOpen ? ' list-closed' : '') + (mobileDetail ? ' show-detail' : '');
  return <main className={classes} style={{ colorScheme: theme === 'system' ? 'light dark' : theme }}>
    <Sidebar open={listOpen} theme={theme} onTheme={setTheme} onToggle={toggleSidebar} onHome={() => { setPage('sessions'); setListOpen(true); setMobileDetail(false); }} onSearch={openSearch} onConnect={() => setPickerOpen(true)}>
      <div className="sidebar-pane" hidden={page !== 'sessions'}>
        {projects.phase === 'loading' && <p className="empty" role="status">{labels.discoveringProjects}</p>}
        {projects.phase === 'failed' && <div className="empty" role="alert">{projects.error.message}<button onClick={() => { void discover(lifetime.current.signal); }}>{labels.retry}</button></div>}
        {snapshot && <SessionBrowser sessions={browser.state.sessions} projects={snapshot.selected} selected={selection?.summary.session ?? null} onSelect={select} />}
        {snapshot && <div className="browser-feedback">
          {browser.state.phase === 'loading' && <span role="status">{labels.loading}</span>}
          {browser.state.phase === 'failed' && <div role="alert">{browser.state.error.message}<button onClick={browser.retry}>{labels.retry}</button></div>}
          {browser.state.phase === 'ready' && browser.state.next && <button onClick={browser.loadMore}>{labels.loadMore}</button>}
          <button onClick={browser.refresh} disabled={browser.state.phase === 'loading'}>{labels.refresh}</button>
        </div>}
      </div>
      <div className="sidebar-pane" hidden={page !== 'search'}><SearchPanel search={client.search} onOpen={target => { void openHit(target); }} onBack={() => setPage('sessions')} /></div>
    </Sidebar>
    {selection ? <Reader key={JSON.stringify([selection.summary.session, selection.position])} summary={selection.summary} loadPage={client.loadPage} target={target} onBack={() => setMobileDetail(false)} /> :
      <section className="reader empty-reader"><h1>{labels.connectFirst}</h1><p className="muted">{labels.emptyReaderNotice}</p><button className="primary-button" onClick={() => setPickerOpen(true)}>{labels.connectProject}</button></section>}
    {openError && <div className="app-error" role="alert">{openError.message}<button onClick={() => setOpenError(null)}>{labels.close}</button></div>}
    {pickerOpen && <ProjectPicker gateway={client} initial={snapshot} onChanged={changed} onClose={() => setPickerOpen(false)} />}
  </main>;
}
