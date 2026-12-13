import { useEffect, useRef, useState } from 'react';
import labels from '../../../../i18n/desktop.zh-CN.json' with { type: 'json' };
import { Icon } from '../../components/ui/Icon.tsx';
import { ProviderIcon } from '../../components/ui/ProviderIcon.tsx';
import type { HistoryLocation, PageLoader } from './history.ts';
import type { SessionSummary } from './browser.ts';
import { Conversation } from './Conversation.tsx';
import { useHistory } from './useHistory.ts';

type ReaderProps = {
  summary: SessionSummary;
  loadPage: PageLoader;
  target: HistoryLocation | null;
  onBack: () => void;
};
export function Reader({ summary, loadPage, target, onBack }: ReaderProps) {
  const [info, setInfo] = useState(false), [process, setProcess] = useState(false);
  const [activeTurn, setActiveTurn] = useState(target?.position?.turnSeq ?? 0);
  const fromTurn = target?.position?.turnSeq ?? 0;
  const reader = useHistory(summary.session, loadPage, fromTurn, process);
  const pane = useRef<HTMLDivElement>(null);
  const positioned = useRef(false);
  const timeline = reader.turns;

  function scrollTo(element: HTMLElement) {
    const scroll = pane.current;
    if (scroll) scroll.scrollTo({ top: scroll.scrollTop + element.getBoundingClientRect().top - scroll.getBoundingClientRect().top - 10 });
  }
  useEffect(() => {
    const position = target?.position, root = pane.current;
    if (!position || !root) return;
    function locate() {
      if (positioned.current || !root || !position) return;
      const item = root.querySelector<HTMLElement>(`[data-position="${position.turnSeq}:${position.itemSeq}"]`);
      if (item) { scrollTo(item); positioned.current = true; }
    }
    // assistant-ui publishes external snapshots after commit. Observe rendered
    // positions rather than assuming data arrival and DOM arrival are identical.
    const observer = new MutationObserver(locate);
    observer.observe(root, { childList: true, subtree: true });
    locate();
    return () => observer.disconnect();
  }, [target]);
  function updateTurnMarker() {
    const top = pane.current?.getBoundingClientRect().top;
    if (top === undefined) return;
    let current = fromTurn;
    for (const element of pane.current?.querySelectorAll<HTMLElement>('[data-turn]') ?? []) {
      if (element.getBoundingClientRect().top <= top + 90) current = Number(element.dataset.turn);
    }
    setActiveTurn(current);
  }
  return <article className="reader" onKeyDown={event => { if (event.key === 'Escape') setInfo(false); }}>
    <header className="reader-header">
      <button className="mobile-back" onClick={onBack} aria-label={labels.back}>‹</button>
      <h1>{summary.title ?? labels.untitled}</h1><ProviderIcon provider={summary.provider} />
      <div className="reader-actions">
        <button onClick={() => { positioned.current = false; reader.refresh(); }} aria-label={labels.refresh}><Icon name="refresh" /></button>
        <button aria-label={labels.info} aria-controls="session-info" aria-expanded={info} onClick={() => setInfo(!info)}><Icon name="menu" /></button>
      </div>
    </header>
    <div className={'reader-body' + (info ? ' info-open' : '')}>
      <div className="history-scroll" ref={pane} onScroll={updateTurnMarker}>
        <div className="history-layout">
          <nav className="turn-nav" aria-label={labels.turn}>
            {timeline.map(turn => {
              const prompt = turn.entries.find(entry => entry.item.kind === 'user_message')?.item.text ?? labels.turn;
              return <button key={turn.seq} title={prompt} aria-label={prompt} aria-current={activeTurn === turn.seq ? 'location' : undefined}
                onClick={() => { const element = pane.current?.querySelector<HTMLElement>(`[data-turn="${turn.seq}"]`); if (element) scrollTo(element); setActiveTurn(turn.seq); }}><span /></button>;
            })}
          </nav>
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
        </div>
      </div>
      {info && <aside id="session-info" className="session-info">
        <header><span>{labels.info}</span><button onClick={() => setInfo(false)} aria-label={labels.close}><Icon name="close" /></button></header>
        <label><input type="checkbox" checked={process} onChange={event => setProcess(event.target.checked)} />{labels.process}</label>
        <dl><dt>{labels.sessionRef}</dt><dd>{summary.session.agent}/{summary.session.nativeId}</dd><dt>{labels.directory}</dt><dd>{summary.cwd ?? labels.unknown}</dd></dl>
        <p className="muted">{labels.localOnly}</p>
      </aside>}
    </div>
  </article>;
}
