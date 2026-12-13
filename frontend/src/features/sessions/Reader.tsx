import { useEffect, useRef, useState } from 'react';
import labels from '../../../../i18n/desktop.zh-CN.json' with { type: 'json' };
import { Icon } from '../../components/ui/Icon.tsx';
import { ProviderIcon, providerName } from '../../components/ui/ProviderIcon.tsx';
import { folderName } from '../projects/projects.ts';
import type { HistoryLocation, PageLoader, SessionIdentity } from './history.ts';
import { sessionRef, type SessionDetail, type SessionSummary } from './browser.ts';
import { Conversation } from './Conversation.tsx';
import { useHistory } from './useHistory.ts';
import { fullTime } from './time.ts';

type ReaderProps = {
  summary: SessionSummary;
  loadDetail: (key: SessionIdentity, signal: AbortSignal) => Promise<SessionDetail>;
  loadPage: PageLoader;
  target: HistoryLocation | null;
  onBack: () => void;
};
type Detail = { phase: 'loading' } | { phase: 'ready'; detail: SessionDetail } | { phase: 'failed'; error: Error };

function tokens(value: number): string {
  return value >= 1_000_000 ? `${(value / 1_000_000).toFixed(1)}M` : value >= 1000 ? `${(value / 1000).toFixed(1)}k` : String(value);
}
function SessionInfo({ summary, detail, process, onProcess, onClose }: {
  summary: SessionSummary; detail: Detail; process: boolean; onProcess: (value: boolean) => void; onClose: () => void;
}) {
  const [copied, setCopied] = useState<'idle' | 'copied' | 'failed'>('idle');
  const command = `asx read ${sessionRef(summary.session)}`;
  async function copy() {
    try { await navigator.clipboard.writeText(command); setCopied('copied'); }
    catch { setCopied('failed'); }
  }
  const value = detail.phase === 'ready' ? detail.detail : null;
  const rows: [string, string][] = [
    [labels.provider, providerName(summary.provider) + (value?.agentVersion ? ` ${value.agentVersion}` : '')],
    [labels.directory, summary.cwd ?? labels.unknown],
    [labels.branch, summary.branch ?? labels.unknown],
    [labels.startedAt, fullTime(summary.startedAt)],
    [labels.lastActiveAt, fullTime(summary.lastActiveAt)],
    [labels.turns, String(value?.turns ?? summary.turns)],
  ];
  if (value) {
    rows.push([labels.models, value.models.join(', ') || labels.unknown]);
    rows.push([labels.tokens, `${tokens(value.inputTokens)} / ${tokens(value.outputTokens)} · ${labels.cacheRead} ${tokens(value.cacheRead)}`]);
  }
  return <aside id="session-info" className="session-info">
    <header><span>{labels.info}</span><button onClick={onClose} aria-label={labels.close}><Icon name="close" /></button></header>
    <label className="process-switch"><input type="checkbox" checked={process} onChange={event => onProcess(event.target.checked)} />{labels.process}</label>
    <dl>{rows.map(([term, text]) => <div key={term}><dt>{term}</dt><dd>{text}</dd></div>)}</dl>
    {detail.phase === 'failed' && <p className="muted" role="alert">{detail.error.message}</p>}
    <div className="session-command"><code>{command}</code>
      <button onClick={() => { void copy(); }} aria-live="polite" title={labels.copyCommand}><Icon name={copied === 'copied' ? 'check' : 'copy'} /></button></div>
    {copied === 'failed' && <p className="muted">{labels.copyFailed}</p>}
    <p className="muted">{labels.localOnly}</p>
  </aside>;
}

export function Reader({ summary, loadDetail, loadPage, target, onBack }: ReaderProps) {
  const [info, setInfo] = useState(false), [process, setProcess] = useState(false);
  const [detail, setDetail] = useState<Detail>({ phase: 'loading' });
  const [activeTurn, setActiveTurn] = useState(target?.position?.turnSeq ?? 0);
  const fromTurn = target?.position?.turnSeq ?? 0;
  const reader = useHistory(summary.session, loadPage, fromTurn, process);
  const pane = useRef<HTMLDivElement>(null);
  const positioned = useRef(false);
  const timeline = reader.turns;

  useEffect(() => {
    const controller = new AbortController();
    setDetail({ phase: 'loading' });
    loadDetail(summary.session, controller.signal).then(
      value => { if (!controller.signal.aborted) setDetail({ phase: 'ready', detail: value }); },
      cause => { if (!controller.signal.aborted) setDetail({ phase: 'failed', error: cause instanceof Error ? cause : new Error(String(cause)) }); });
    return () => controller.abort();
  }, [summary.session.agent, summary.session.nativeId, loadDetail]);
  function scrollTo(element: HTMLElement, behavior: ScrollBehavior = 'auto') {
    const scroll = pane.current;
    if (scroll) scroll.scrollTo({ top: scroll.scrollTop + element.getBoundingClientRect().top - scroll.getBoundingClientRect().top - 24, behavior });
  }
  useEffect(() => {
    const position = target?.position, root = pane.current;
    if (!position || !root) return;
    function locate() {
      if (positioned.current || !root || !position) return;
      const item = root.querySelector<HTMLElement>(`[data-position="${position.turnSeq}:${position.itemSeq}"]`);
      if (item) { scrollTo(item); item.classList.add('located'); positioned.current = true; }
    }
    const observer = new MutationObserver(locate);
    observer.observe(root, { childList: true, subtree: true });
    locate();
    return () => observer.disconnect();
  }, [target]);
  function updateTurnMarker() {
    const top = pane.current?.getBoundingClientRect().top;
    if (top === undefined) return;
    let current = fromTurn;
    for (const element of pane.current?.querySelectorAll<HTMLElement>('.user-message[data-turn]') ?? []) {
      if (element.getBoundingClientRect().top <= top + 120) current = Number(element.dataset.turn);
    }
    setActiveTurn(current);
  }
  const subtitle = [summary.project ? folderName(summary.project) : null, summary.branch].filter(Boolean).join(' · ');
  return <article className="reader" onKeyDown={event => { if (event.key === 'Escape') setInfo(false); }}>
    <header className="reader-header">
      <button className="mobile-back" onClick={onBack} aria-label={labels.back}>‹</button>
      <ProviderIcon provider={summary.provider} />
      <div className="reader-title"><h1 title={summary.title ?? labels.untitled}>{summary.title ?? labels.untitled}</h1>{subtitle && <small>{subtitle}</small>}</div>
      <div className="reader-actions">
        <button onClick={() => { positioned.current = false; reader.refresh(); }} aria-label={labels.reload} title={labels.reload}><Icon name="refresh" /></button>
        <button aria-label={labels.info} title={labels.info} aria-controls="session-info" aria-expanded={info} onClick={() => setInfo(!info)}><Icon name="info" /></button>
      </div>
    </header>
    <div className={'reader-body' + (info ? ' info-open' : '')}>
      <div className="history-scroll" ref={pane} onScroll={updateTurnMarker}>
        <div className="conversation">
          <Conversation turns={timeline} loadResults={reader.loadResults} target={target?.position ?? null} />
          {reader.errors.length > 0 && <div className="read-error" role="alert">
            {labels.readFailure}<details><summary>{labels.message}</summary>{reader.errors.map(({ kind, error }) => <pre key={kind}>{error.message}</pre>)}</details>
            <button onClick={reader.retry}>{labels.retry}</button>
          </div>}
          {reader.loading && <p className="muted" role="status">{labels.loading}</p>}
          {reader.hasMore && <button className="load-more" onClick={reader.loadMore}>{labels.loadMore}</button>}
          {reader.empty && <p className="muted">{labels.noMessages}</p>}
        </div>
        {timeline.length > 1 && <nav className="turn-nav" aria-label={labels.turnOutline}>
          {timeline.map(turn => {
            const prompt = turn.entries.find(entry => entry.item.kind === 'user_message')?.item.text ?? labels.turn;
            return <button key={turn.seq} aria-current={activeTurn === turn.seq ? 'location' : undefined}
              onClick={() => { const element = pane.current?.querySelector<HTMLElement>(`[data-turn="${turn.seq}"]`); if (element) scrollTo(element, 'smooth'); setActiveTurn(turn.seq); }}>
              <span className="turn-bar" /><span className="turn-label"><b>{turn.seq + 1}</b>{prompt.slice(0, 80)}</span>
            </button>;
          })}
        </nav>}
      </div>
      {info && <SessionInfo summary={summary} detail={detail} process={process} onProcess={setProcess} onClose={() => setInfo(false)} />}
    </div>
  </article>;
}
