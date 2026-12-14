import { Icon } from '../../components/ui/Icon.tsx';
import { useAgentName } from '../../components/ui/AgentIcon.tsx';
import { ErrorText } from '../../components/ui/ErrorText.tsx';
import { ResizeHandle, type PaneWidth } from '../../components/ui/ResizeHandle.tsx';
import { sessionRef, type SessionDetail, type SessionSummary } from '../../domain/session.ts';
import type { Phase } from '../../lib/async.ts';
import { useClipboard } from '../../lib/clipboard.ts';
import { formatTokens, fullTime } from '../../lib/format.ts';
import { labels } from '../../lib/i18n.ts';

export function SessionInfo({ pane, summary, detail, process, onProcess, onClose }: {
  pane: PaneWidth; summary: SessionSummary; detail: Phase<SessionDetail>; process: boolean; onProcess: (value: boolean) => void; onClose: () => void;
}) {
  const { state: copied, copy } = useClipboard();
  const command = `asx read ${sessionRef(summary.session)}`;
  const value = detail.phase === 'ready' ? detail.value : null;
  const agentName = useAgentName(summary.session.agent);
  const rows: [string, string][] = [
    [labels.provider, agentName + (value?.agentVersion ? ` ${value.agentVersion}` : '')],
    [labels.directory, summary.cwd ?? labels.unknown],
    [labels.branch, summary.branch ?? labels.unknown],
    [labels.startedAt, fullTime(summary.startedAt)],
    [labels.lastActiveAt, fullTime(summary.lastActiveAt)],
    [labels.turns, String(value?.turns ?? summary.turns)],
  ];
  if (value) {
    rows.push([labels.models, value.models.join(', ') || labels.unknown]);
    rows.push([labels.tokens, `${formatTokens(value.inputTokens)} / ${formatTokens(value.outputTokens)} · ${labels.cacheRead} ${formatTokens(value.cacheRead)}`]);
  }
  return <aside id="session-info" className="session-info">
    <ResizeHandle pane={pane} edge="start" label={labels.resizeInfo} />
    <div className="session-info-body">
      <header><span>{labels.info}</span><button onClick={onClose} aria-label={labels.close}><Icon name="close" /></button></header>
      <label className="process-switch"><input type="checkbox" checked={process} onChange={event => onProcess(event.target.checked)} />{labels.process}</label>
      <dl>{rows.map(([term, text]) => <div key={term}><dt>{term}</dt><dd>{text}</dd></div>)}</dl>
      {detail.phase === 'failed' && <p className="muted" role="alert"><ErrorText error={detail.error} /></p>}
      <div className="session-command"><code>{command}</code>
        <button onClick={() => copy(command)} aria-live="polite" title={labels.copyCommand}><Icon name={copied === 'copied' ? 'check' : 'copy'} /></button></div>
      {copied === 'failed' && <p className="muted">{labels.copyFailed}</p>}
    </div>
  </aside>;
}
