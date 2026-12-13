import { useState } from 'react';
import labels from '../../../../i18n/desktop.zh-CN.json' with { type: 'json' };
import { Icon } from '../../components/ui/Icon.tsx';
import { ProviderIcon } from '../../components/ui/ProviderIcon.tsx';
import { folderName } from '../projects/projects.ts';
import { sessionIdentity, type SessionSummary } from './browser.ts';
import type { SessionIdentity } from './history.ts';
import { relativeTime } from './time.ts';
import { useProjectSessions, type SessionLoader } from './useProjectSessions.ts';

export function ProjectSection({ project, load, selected, now, onSelect, onRemove }: {
  project: string;
  load: SessionLoader;
  selected: SessionIdentity | null;
  now: number;
  onSelect: (summary: SessionSummary) => void;
  onRemove: () => void;
}) {
  const [open, setOpen] = useState(true);
  const { state, loadMore, retry } = useProjectSessions(load, project, 5000);
  const chosen = selected ? sessionIdentity(selected) : null;
  return <section className="project-section">
    <div className="project-heading">
      <button className="project-toggle" aria-expanded={open} onClick={() => setOpen(!open)} title={project}>
        <span className={open ? '' : 'folded'}><Icon name="chevron" /></span><span className="project-name">{folderName(project)}</span>
      </button>
      <button className="project-remove" aria-label={`${labels.removeProject} ${folderName(project)}`} title={labels.removeProjectHint} onClick={onRemove}><Icon name="remove" /></button>
    </div>
    {open && <div className="project-sessions">
      {state.sessions.map(summary => <button key={sessionIdentity(summary.session)} className="session-row"
        aria-current={chosen === sessionIdentity(summary.session) ? 'page' : undefined}
        title={summary.title ?? labels.untitled} onClick={() => onSelect(summary)}>
        <span className="session-title">{summary.title ?? labels.untitled}</span>
        <span className="session-meta"><ProviderIcon provider={summary.provider} /><time dateTime={summary.lastActiveAt ?? undefined}>{relativeTime(summary.lastActiveAt, now)}</time></span>
      </button>)}
      {state.phase === 'ready' && state.sessions.length === 0 && <p className="waiting-sessions">{labels.waitingSessions}</p>}
      {state.phase === 'loading' && state.sessions.length === 0 && <p className="waiting-sessions" role="status">{labels.loadingSessions}</p>}
      {state.phase === 'failed' && <p className="waiting-sessions" role="alert">{state.error.message} <button onClick={retry}>{labels.retry}</button></p>}
      {state.phase === 'ready' && state.next && <button className="more-sessions" onClick={loadMore}>{labels.moreSessions}</button>}
    </div>}
  </section>;
}
