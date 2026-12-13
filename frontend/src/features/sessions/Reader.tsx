import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import labels from '../../../../i18n/desktop.zh-CN.json' with { type: 'json' };
import { Icon } from '../../components/ui/Icon.tsx';
import { AgentIcon, useAgentName } from '../../components/ui/AgentIcon.tsx';
import { folderName } from '../projects/projects.ts';
import type { HistoryLocation, PageLoader, SessionIdentity } from './history.ts';
import { sessionRef, type SessionDetail, type SessionSummary } from './browser.ts';
import { Conversation } from './Conversation.tsx';
import { useHistory } from './useHistory.ts';
import type { OutlineLoader, OutlineTurn } from './outline.ts';
import { createFollow, turnMargin, type ScrollBox } from './follow.ts';
import type { TimelineTurn } from './timeline.ts';
import { fullTime } from './time.ts';
import type { AttachmentAccess } from './attachments.ts';

type ReaderProps = {
  summary: SessionSummary;
  loadDetail: (key: SessionIdentity, signal: AbortSignal) => Promise<SessionDetail>;
  loadPage: PageLoader;
  loadOutline: OutlineLoader;
  attachments: AttachmentAccess;
  target: HistoryLocation | null;
  onBack: () => void;
};
const tailTurns = 10, edgeDistance = 2400;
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

export function Reader({ summary, loadDetail, loadPage, loadOutline, attachments, target, onBack }: ReaderProps) {
  const [info, setInfo] = useState(false), [process, setProcess] = useState(false);
  const [detail, setDetail] = useState<Detail>({ phase: 'loading' });
  const [activeTurn, setActiveTurn] = useState(target?.position?.turnSeq ?? 0);
  const [start, setStart] = useState(() => target?.position ? target.position.turnSeq : Math.max(0, summary.turns - tailTurns));
  const reader = useHistory(summary.session, loadPage, start, process);
  const follow = useRef(createFollow(target?.position ? null : { kind: 'bottom' }));
  const pane = useRef<HTMLDivElement>(null), body = useRef<HTMLDivElement>(null), outline = useRef<HTMLElement>(null);
  const [turnList, setTurnList] = useState<readonly OutlineTurn[]>([]), [outlineError, setOutlineError] = useState<Error | null>(null);
  const [peek, setPeek] = useState<{ seq: number; top: number; text: string } | null>(null);
  const positioned = useRef(false);
  const pending = useRef(false), shown = useRef<readonly TimelineTurn[]>([]);
  const holdFor = () => { const followed = follow.current.target; return followed?.kind === 'turn' ? followed.seq : shown.current[0]?.seq ?? null; };
  const waiting = pending.current && (reader.fromTurn !== start || !reader.turns.some(turn => turn.seq === holdFor()));
  const timeline = waiting ? shown.current : reader.turns;
  shown.current = timeline;

  useEffect(() => {
    const nav = outline.current, mark = nav?.querySelector<HTMLElement>('[aria-current]');
    if (!nav || !mark) return;
    nav.scrollTop = mark.offsetTop + mark.offsetHeight / 2 - nav.clientHeight / 2;
  }, [activeTurn]);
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
  useEffect(() => {
    const controller = new AbortController();
    setTurnList([]); setOutlineError(null);
    loadOutline(summary.session, controller.signal).then(
      turns => { if (!controller.signal.aborted) setTurnList(turns); },
      cause => { if (!controller.signal.aborted) setOutlineError(cause instanceof Error ? cause : new Error(String(cause))); });
    return () => controller.abort();
  }, [summary.session.agent, summary.session.nativeId, loadOutline]);
  function jumpTo(seq: number) {
    setActiveTurn(seq);
    const element = pane.current?.querySelector<HTMLElement>(`.user-message[data-turn="${seq}"]`) ?? pane.current?.querySelector<HTMLElement>(`[data-turn="${seq}"]`);
    if (element) { scrollTo(element, 'smooth'); return; }
    follow.current.set({ kind: 'turn', seq, offset: turnMargin }); pending.current = true; positioned.current = true;
    setStart(seq);
  }
  function followBox(): ScrollBox | null {
    const root = pane.current;
    if (!root) return null;
    return {
      get scrollTop() { return root.scrollTop; },
      set scrollTop(value: number) { root.scrollTop = value; },
      get scrollHeight() { return root.scrollHeight; },
      get clientHeight() { return root.clientHeight; },
      offsetOfTurn(seq) {
        const element = root.querySelector<HTMLElement>(`.user-message[data-turn="${seq}"]`) ?? root.querySelector<HTMLElement>(`[data-turn="${seq}"]`);
        return element ? root.scrollTop + element.getBoundingClientRect().top - root.getBoundingClientRect().top : null;
      },
      firstVisibleTurn() {
        const top = root.getBoundingClientRect().top;
        for (const element of root.querySelectorAll<HTMLElement>('[data-turn]')) {
          const rect = element.getBoundingClientRect();
          if (rect.bottom > top) {
            const seq = Number(element.dataset.turn), head = root.querySelector<HTMLElement>(`.user-message[data-turn="${seq}"]`) ?? element;
            return { seq, offset: head.getBoundingClientRect().top - top };
          }
        }
        return null;
      },
    };
  }
  useLayoutEffect(() => {
    if (pending.current && !waiting) pending.current = false;
    const box = followBox();
    if (box) follow.current.apply(box);
    updateTurnMarker();
  }, [timeline]);
  useEffect(() => {
    const root = pane.current, content = root?.firstElementChild;
    if (!root || !content) return;
    const restore = () => { const box = followBox(); if (box && follow.current.apply(box)) updateTurnMarker(); edges.current(); };
    const resized = new ResizeObserver(restore), mutated = new MutationObserver(restore);
    resized.observe(content);
    mutated.observe(content, { childList: true, subtree: true, characterData: true });
    return () => { resized.disconnect(); mutated.disconnect(); };
  }, []);
  function loadNearEdges() {
    const root = pane.current;
    if (!root || reader.loading || reader.errors.length > 0) return;
    if (reader.hasMore && (waiting || follow.current.target?.kind === 'bottom' || root.scrollHeight - root.scrollTop - root.clientHeight < edgeDistance)) { reader.loadMore(); return; }
    if (waiting || start === 0 || root.scrollTop >= edgeDistance) return;
    if (timeline.length === 0) return;
    pending.current = true;
    positioned.current = true;
    setStart(Math.max(0, start - tailTurns));
  }
  const edges = useRef(loadNearEdges);
  edges.current = loadNearEdges;
  useEffect(loadNearEdges, [timeline, reader.turns, reader.fromTurn, start, reader.loading, reader.hasMore, reader.errors.length, waiting]);
  function onScroll() {
    setPeek(null);
    const box = followBox();
    if (box) follow.current.observe(box);
    loadNearEdges();
    updateTurnMarker();
  }
  function updateTurnMarker() {
    const top = pane.current?.getBoundingClientRect().top;
    if (top === undefined) return;
    let current = start;
    for (const element of pane.current?.querySelectorAll<HTMLElement>('.user-message[data-turn]') ?? []) {
      if (element.getBoundingClientRect().top <= top + 120) current = Number(element.dataset.turn);
    }
    const root = pane.current;
    if (root && root.scrollHeight - root.scrollTop - root.clientHeight < 4) {
      const last = root.querySelectorAll<HTMLElement>('.user-message[data-turn]');
      if (last.length) current = Number(last[last.length - 1]!.dataset.turn);
    }
    setActiveTurn(current);
  }
  const outlineTurns: readonly OutlineTurn[] = turnList.length > 0 ? turnList : timeline.map(turn => ({
    seq: turn.seq, prompt: (turn.entries.find(entry => entry.item.kind === 'user_message')?.item.text ?? labels.turn).slice(0, 80),
  }));
  const subtitle = [summary.project ? folderName(summary.project) : null, summary.branch].filter(Boolean).join(' · ');
  return <article className="reader" onKeyDown={event => { if (event.key === 'Escape') setInfo(false); }}>
    <header className="reader-header">
      <button className="mobile-back" onClick={onBack} aria-label={labels.back}>‹</button>
      <AgentIcon agent={summary.session.agent} />
      <div className="reader-title"><h1 title={summary.title ?? labels.untitled}>{summary.title ?? labels.untitled}</h1>{subtitle && <small>{subtitle}</small>}</div>
      <div className="reader-actions">
        <button onClick={() => { positioned.current = false; follow.current.set(target?.position ? null : { kind: 'bottom' }); reader.refresh(); }} aria-label={labels.reload} title={labels.reload}><Icon name="refresh" /></button>
        <button aria-label={labels.info} title={labels.info} aria-controls="session-info" aria-expanded={info} onClick={() => setInfo(!info)}><Icon name="info" /></button>
      </div>
    </header>
    <div className={'reader-body' + (info ? ' info-open' : '')} ref={body}>
      <div className="history-scroll" ref={pane} onScroll={onScroll}>
        <div className="conversation">
          <Conversation turns={timeline} loadResults={reader.loadResults} target={target?.position ?? null} attachments={attachments} />
          {reader.errors.length > 0 && <div className="read-error" role="alert">
            {labels.readFailure}<details><summary>{labels.message}</summary>{reader.errors.map(({ kind, error }) => <pre key={kind}>{error.message}</pre>)}</details>
            <button onClick={reader.retry}>{labels.retry}</button>
          </div>}
          {outlineError && <p className="muted" role="alert">{labels.outlineFailure} {outlineError.message}</p>}
          {reader.loading && <p className="muted" role="status">{labels.loading}</p>}
          {reader.empty && <p className="muted">{labels.noMessages}</p>}
        </div>

      </div>
      {outlineTurns.length > 1 && <nav className="turn-nav" ref={outline} aria-label={labels.turnOutline} onScroll={() => setPeek(null)}>
        {outlineTurns.map(turn => {
          const show = (event: { currentTarget: HTMLElement }) => {
            const frame = body.current?.getBoundingClientRect(), rect = event.currentTarget.getBoundingClientRect();
            if (frame) setPeek({ seq: turn.seq, top: rect.top + rect.height / 2 - frame.top, text: turn.prompt });
          };
          return <button key={turn.seq} aria-current={activeTurn === turn.seq ? 'location' : undefined} aria-label={`${turn.seq + 1} ${turn.prompt}`}
            onMouseEnter={show} onFocus={show} onMouseLeave={() => setPeek(null)} onBlur={() => setPeek(null)} onClick={() => jumpTo(turn.seq)}>
            <span className="turn-bar" />
          </button>;
        })}
      </nav>}
      {peek && <div className="turn-peek" style={{ top: peek.top }} aria-hidden="true"><b>{peek.seq + 1}</b>{peek.text}</div>}
      {info && <SessionInfo summary={summary} detail={detail} process={process} onProcess={setProcess} onClose={() => setInfo(false)} />}
    </div>
  </article>;
}
