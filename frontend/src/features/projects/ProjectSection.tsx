import './projects.css';
import { useState } from 'react';
import { labels } from '../../lib/i18n.ts';
import { Icon } from '../../components/ui/Icon.tsx';
import { AgentIcon } from '../../components/ui/AgentIcon.tsx';
import { ErrorText } from '../../components/ui/ErrorText.tsx';
import { sessionKey, type SessionIdentity, type SessionSummary } from '../../domain/session.ts';
import { folderName, relativeTime } from '../../lib/format.ts';
import { sessionRows } from './session-rows.ts';
import type { SessionLoader } from './session-list.ts';
import { useSessionList } from './useSessionList.ts';

export function ProjectSection({ project, load, selected, now, onSelect }: {
  project: string;
  load: SessionLoader;
  selected: SessionIdentity | null;
  now: number;
  onSelect: (summary: SessionSummary) => void;
}) {
  const [open, setOpen] = useState(true);
  const [expanded, setExpanded] = useState(false);
  const { state, loadMore, reset, retry } = useSessionList(load, project, 5000);
  const chosen = selected ? sessionKey(selected) : null;
  const view = sessionRows(state.sessions, state.next, expanded, summary => sessionKey(summary.session) === chosen);
  const collapse = () => { setExpanded(false); reset(); };
  return <section className="project-section">
    <div className="project-heading">
      <button className="project-toggle" aria-expanded={open} onClick={() => setOpen(!open)} title={project}>
        <span className={open ? '' : 'folded'}><Icon name="chevron" /></span><span className="project-name">{folderName(project)}</span>
      </button>
    </div>
    {open && <div className="project-sessions">
      {view.rows.map(summary => <button key={sessionKey(summary.session)} className="session-row"
        aria-current={chosen === sessionKey(summary.session) ? 'page' : undefined}
        title={summary.title ?? labels.untitled} onClick={() => onSelect(summary)}>
        <span className="session-title">{summary.title ?? labels.untitled}</span>
        <span className="session-meta"><AgentIcon agent={summary.session.agent} /><time dateTime={summary.lastActiveAt ?? undefined}>{relativeTime(summary.lastActiveAt, now)}</time></span>
      </button>)}
      {state.phase === 'ready' && state.sessions.length === 0 && <p className="waiting-sessions">{labels.waitingSessions}</p>}
      {state.phase === 'loading' && state.sessions.length === 0 && <p className="waiting-sessions" role="status">{labels.loading}</p>}
      {state.phase === 'failed' && <p className="waiting-sessions" role="alert"><ErrorText error={state.error} /> <button onClick={retry}>{labels.retry}</button></p>}
      {(view.more || view.collapse) && <div className="session-list-controls">
        {view.more && <button className="more-sessions" onClick={view.more === 'expand' ? () => setExpanded(true) : loadMore}>{labels.showMore}</button>}
        {view.collapse && <button className="more-sessions" onClick={collapse}>{labels.fewerSessions}</button>}
      </div>}
    </div>}
  </section>;
}
