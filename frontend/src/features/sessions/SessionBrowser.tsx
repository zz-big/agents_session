import { useState } from 'react';
import labels from '../../../../i18n/desktop.zh-CN.json' with { type: 'json' };
import { Icon } from '../../components/ui/Icon.tsx';
import { ProviderIcon } from '../../components/ui/ProviderIcon.tsx';
import { sessionIdentity, type SessionSummary } from './browser.ts';
import type { SessionIdentity } from './history.ts';

export function SessionBrowser({ sessions, projects, selected, onSelect }: {
  sessions: readonly SessionSummary[];
  projects: readonly string[];
  selected: SessionIdentity | null;
  onSelect: (summary: SessionSummary) => void;
}) {
  const [collapsed, setCollapsed] = useState(new Set<string>());
  function toggle(cwd: string) {
    setCollapsed(previous => { const next = new Set(previous); if (next.has(cwd)) next.delete(cwd); else next.add(cwd); return next; });
  }
  // The complete catalog supplies folders even before capture has committed
  // their first session. Session pages never masquerade as a project index.
  return <div className="session-browser"><div className="project-list">{projects.map(cwd => <section key={cwd}>
    <button className="project-heading" aria-expanded={!collapsed.has(cwd)} onClick={() => toggle(cwd)}>
      <span className={collapsed.has(cwd) ? 'folded' : ''}><Icon name="chevron" /></span><Icon name="folder" /><span>{cwd.split('/').filter(Boolean).at(-1)}</span>
    </button>
    {!collapsed.has(cwd) && <div className="project-sessions">{sessions.filter(summary => summary.cwd === cwd).map(summary =>
      <button key={sessionIdentity(summary.session)} aria-pressed={selected !== null && sessionIdentity(selected) === sessionIdentity(summary.session)} onClick={() => onSelect(summary)}>
        <span>{summary.title ?? labels.untitled}</span><ProviderIcon provider={summary.provider} />
      </button>)}{!sessions.some(summary => summary.cwd === cwd) && <p className="waiting-sessions">{labels.waitingSessions}</p>}</div>}
  </section>)}{projects.length === 0 && <p className="empty">{labels.connectFirst}</p>}</div></div>;
}
