import './reader.css';
import { useRef, useState } from 'react';
import { Icon } from '../../components/ui/Icon.tsx';
import { AgentIcon } from '../../components/ui/AgentIcon.tsx';
import { ErrorText } from '../../components/ui/ErrorText.tsx';
import { widthVariable, type PaneWidth } from '../../components/ui/ResizeHandle.tsx';
import type { HistoryLocation, OutlineTurn } from '../../domain/history.ts';
import type { SessionDetail, SessionIdentity, SessionSummary } from '../../domain/session.ts';
import { useAsync } from '../../lib/async.ts';
import { labels } from '../../lib/i18n.ts';
import type { AttachmentAccess } from './conversation/attachments.ts';
import { Conversation } from './conversation/Conversation.tsx';
import type { PageLoader } from './model/history.ts';
import type { OutlineLoader } from './outline.ts';
import { SessionInfo } from './SessionInfo.tsx';
import { TurnNav } from './TurnNav.tsx';
import { useReadingPosition } from './useReadingPosition.ts';

type ReaderProps = {
  summary: SessionSummary;
  loadDetail: (key: SessionIdentity, signal: AbortSignal) => Promise<SessionDetail>;
  loadPage: PageLoader;
  loadOutline: OutlineLoader;
  attachments: AttachmentAccess;
  target: HistoryLocation | null;
  infoPane: PaneWidth;
};

export function Reader({ summary, loadDetail, loadPage, loadOutline, attachments, target, infoPane }: ReaderProps) {
  const [info, setInfo] = useState(false), [process, setProcess] = useState(false), [reloads, setReloads] = useState(0);
  const detail = useAsync(signal => loadDetail(summary.session, signal), [summary.session.agent, summary.session.nativeId, loadDetail, reloads]);
  const outline = useAsync(signal => loadOutline(summary.session, signal), [summary.session.agent, summary.session.nativeId, loadOutline, reloads]);
  const { pane, timeline, history, activeTurn, jumpTo, onScroll, refresh } = useReadingPosition(summary.session, loadPage, target, process);
  const reload = () => { setReloads(count => count + 1); refresh(); };
  const body = useRef<HTMLDivElement>(null);
  const outlineTurns: readonly OutlineTurn[] = outline.phase === 'ready' && outline.value.length > 0 ? outline.value : timeline.map(turn => ({
    seq: turn.seq, prompt: (turn.entries.find(entry => entry.item.kind === 'user_message')?.item.text ?? labels.untitledTurn).slice(0, 80),
  }));
  return <article className="reader" onKeyDown={event => { if (event.key === 'Escape') setInfo(false); }}>
    <header className="reader-header">
      <AgentIcon agent={summary.session.agent} />
      <h1 className="reader-title" title={summary.title ?? labels.untitled}>{summary.title ?? labels.untitled}</h1>
      <div className="reader-actions">
        <button onClick={reload} aria-label={labels.reload} title={labels.reload}><Icon name="refresh" /></button>
        <button aria-label={labels.info} title={labels.info} aria-controls="session-info" aria-expanded={info} onClick={() => setInfo(!info)}><Icon name="info" /></button>
      </div>
    </header>
    <div className={'reader-body' + (info ? ' info-open' : '')} ref={body} style={widthVariable('--info-width', infoPane)}>
      <div className="history-scroll" ref={pane} onScroll={onScroll}>
        <div className="conversation">
          <Conversation turns={timeline} loadResults={history.loadResults} target={target?.position ?? null} attachments={attachments} />
          {history.errors[0] && <div className="read-error" role="alert">
            <ErrorText error={history.errors[0].error} fallback={labels.readFailure} detailed={false} /><details><summary>{labels.errorDetails}</summary>{history.errors.map(({ kind, direction, error }) => <pre key={`${direction}:${kind}`}>{error.message}</pre>)}</details>
            <button onClick={history.retry}>{labels.retry}</button>
          </div>}
          {outline.phase === 'failed' && <p className="muted" role="alert"><ErrorText error={outline.error} fallback={`${labels.outlineFailure} ${outline.error.message}`} /></p>}
          {history.loading && <p className="muted" role="status">{labels.loading}</p>}
          {history.empty && <p className="muted">{labels.noMessages}</p>}
        </div>
      </div>
      <TurnNav turns={outlineTurns} active={activeTurn} frame={body} scroller={pane} onJump={jumpTo} />
      {info && <SessionInfo pane={infoPane} summary={summary} detail={detail} process={process} onProcess={setProcess} onClose={() => setInfo(false)} />}
    </div>
  </article>;
}
