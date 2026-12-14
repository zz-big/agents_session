import './conversation.css';
import { createContext, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { useClipboard } from '../../../lib/clipboard.ts';
import { format, labels } from '../../../lib/i18n.ts';
import { Icon } from '../../../components/ui/Icon.tsx';
import type { HistoryLocation } from '../../../domain/history.ts';
import { foldTurn, type TimelineEntry, type TimelineTurn, type TurnFold } from '../model/timeline.ts';
import { MessageContent } from './MessageContent.tsx';
import { toolDetail, toolLabel } from './tools.ts';
import { Attachments } from './Attachments.tsx';
import { positionValue, turnHeadClass } from '../dom.ts';
import type { AttachmentAccess } from './attachments.ts';

type Reading = {
  loadResults: () => void;
  target: HistoryLocation['position'];
  expanded: ReadonlySet<number>;
  toggle: (turn: number) => void;
  attachments: AttachmentAccess;
};
const ReadingContext = createContext<Reading | null>(null);
function useReading() {
  const reading = useContext(ReadingContext);
  if (!reading) throw new Error('conversation: missing reading context');
  return reading;
}
const textOf = (entry: TimelineEntry) => entry.item.text ?? labels.unknownText;
function PlainText({ text }: { text: string }) { return <div className="message-text">{text}</div>; }

function Disclosure({ entry, title, children, onOpen, resultSeq, className }: {
  entry: TimelineEntry; title: ReactNode; children: ReactNode; onOpen?: () => void; resultSeq?: number; className?: string;
}) {
  const { target } = useReading();
  const targeted = target?.turnSeq === entry.item.turnSeq &&
    (target.itemSeq === entry.item.seq || target.itemSeq === resultSeq);
  const [open, setOpen] = useState(targeted);
  useEffect(() => { if (targeted) onOpen?.(); }, [targeted, onOpen]);
  return <div className={'history-disclosure' + (className ? ` ${className}` : '')}>
    <button type="button" className="history-disclosure-trigger" aria-expanded={open}
      onClick={() => { setOpen(!open); if (!open) onOpen?.(); }}><Icon name="chevron" />{title}</button>
    {open && <div className="history-disclosure-content">{children}</div>}
  </div>;
}
function HistoryTool({ entry }: { entry: Extract<TimelineEntry, { type: 'tool' }> }) {
  const { loadResults, attachments } = useReading();
  const result = entry.result, call = entry.call;
  const args = call?.argSummary ?? entry.item.text;
  return <Disclosure entry={entry} className="tool-step" title={<><span className="tool-name">{call ? toolLabel(call.name) : labels.result}</span>
    <span className="tool-summary">{toolDetail(args)}</span>
    {call?.ok === false && <small className="tool-failed">{labels.failed}</small>}</>}
    resultSeq={resultSeq(entry)}
    onOpen={result.status === 'not-loaded' ? loadResults : undefined}>
    {args && <pre className="tool-arguments">{args}</pre>}
    {result.status === 'loaded' ? <pre data-position={positionValue({ turnSeq: result.item.turnSeq, itemSeq: result.item.seq })}>{result.item.text ?? labels.unknownText}</pre> :
      <p className="muted">{result.status === 'not-loaded' ? <button onClick={loadResults}>{labels.resultUnloaded}</button> :
        result.status === 'missing' ? labels.resultMissing : labels.resultUnknown}</p>}
    <Attachments attachments={entry.attachments} access={attachments} />
  </Disclosure>;
}
function ReplyActions({ text }: { text: string }) {
  const { state, copy } = useClipboard();
  return <div className="reply-actions">
    <button className="copy-reply" onClick={() => copy(text)} aria-live="polite" title={labels.copy}>
      <Icon name={state === 'copied' ? 'check' : 'copy'} /><span>{state === 'failed' ? labels.copyFailed : state === 'copied' ? labels.copied : labels.copy}</span>
    </button>
  </div>;
}
function processSummary(fold: TurnFold): string {
  const parts: string[] = [];
  if (fold.tools) parts.push(format(labels.foldTools, { n: fold.tools }));
  if (fold.notes) parts.push(format(labels.foldNotes, { n: fold.notes }));
  if (fold.reasoning) parts.push(format(labels.foldReasoning, { n: fold.reasoning }));
  if (fold.compactions) parts.push(labels.compaction);
  return parts.join(' · ') || labels.foldOther;
}
function EntryContent({ entry }: { entry: TimelineEntry }) {
  const { attachments } = useReading();
  const { item } = entry;
  if (entry.type === 'tool') return <HistoryTool entry={entry} />;
  if (entry.type === 'result') return <Disclosure entry={entry} title={`${labels.result} · ${entry.relation === 'unresolved' ? labels.unresolved : labels.unlinked}`}>
    <PlainText text={textOf(entry)} />
    <Attachments attachments={entry.attachments} access={attachments} />
  </Disclosure>;
  if (item.kind === 'compaction') return <Disclosure entry={entry} title={labels.compaction}><MessageContent text={textOf(entry)} /></Disclosure>;
  if (item.kind === 'reasoning') return <Disclosure entry={entry} title={labels.reasoning}><MessageContent text={textOf(entry)} /></Disclosure>;
  if (item.kind === 'user_message') return item.text === '' && entry.attachments.length > 0 ? null : <PlainText text={textOf(entry)} />;
  return <MessageContent text={textOf(entry)} />;
}
function HistoryMessage({ entry, fold }: { entry: TimelineEntry; fold: TurnFold }) {
  const { item } = entry;
  const { expanded, toggle, attachments } = useReading();
  const user = item.kind === 'user_message';
  const inProcess = fold.process.has(item.seq);
  const open = expanded.has(item.turnSeq);
  const first = inProcess && Math.min(...fold.process) === item.seq;
  const toggleRow = first && <button className="process-toggle" aria-expanded={open} onClick={() => toggle(item.turnSeq)}>
    <Icon name="chevron" /><span>{processSummary(fold)}</span>
  </button>;
  if (inProcess && !open) return <div className="process-fold" data-turn={item.turnSeq}>{toggleRow}</div>;
  const reply = item.seq === fold.reply;
  return <>
    {toggleRow}
    <div data-turn={item.turnSeq} data-position={positionValue({ turnSeq: item.turnSeq, itemSeq: item.seq })}
      className={user ? turnHeadClass : reply ? 'assistant-message' : 'process-message'}>
      <EntryContent entry={entry} />
      {entry.type === 'item' && <Attachments attachments={entry.attachments} access={attachments} />}
      {reply && item.text !== null && <ReplyActions text={item.text} />}
    </div>
  </>;
}
function resultSeq(entry: TimelineEntry): number | undefined {
  if (entry.type !== 'tool') return undefined;
  return entry.result.status === 'loaded' ? entry.result.item.seq : 'itemSeq' in entry.result ? entry.result.itemSeq : undefined;
}
function targetInProcess(turns: readonly TimelineTurn[], folds: ReadonlyMap<number, TurnFold>, target: NonNullable<HistoryLocation['position']>): boolean {
  const turn = turns.find(candidate => candidate.seq === target.turnSeq), fold = folds.get(target.turnSeq);
  if (!turn || !fold) return false;
  return turn.entries.some(entry => fold.process.has(entry.item.seq) && (entry.item.seq === target.itemSeq || resultSeq(entry) === target.itemSeq));
}
export function Conversation({ turns, loadResults, target, attachments }: {
  turns: readonly TimelineTurn[]; loadResults: () => void; target: HistoryLocation['position']; attachments: AttachmentAccess;
}) {
  const folds = useMemo(() => new Map(turns.map(turn => [turn.seq, foldTurn(turn)])), [turns]);
  const initiallyRevealed = target !== null && targetInProcess(turns, folds, target);
  const [expanded, setExpanded] = useState<ReadonlySet<number>>(() => new Set(initiallyRevealed && target ? [target.turnSeq] : []));
  const revealed = useRef(initiallyRevealed);
  useEffect(() => {
    if (!target || revealed.current || !targetInProcess(turns, folds, target)) return;
    revealed.current = true;
    setExpanded(previous => new Set([...previous, target.turnSeq]));
  }, [target, folds, turns]);
  const reading = useMemo<Reading>(() => ({
    loadResults, target, expanded, attachments,
    toggle: turn => setExpanded(previous => { const next = new Set(previous); if (next.has(turn)) next.delete(turn); else next.add(turn); return next; }),
  }), [loadResults, target, expanded, attachments]);
  return <ReadingContext.Provider value={reading}>
    <div className="conversation">{turns.map(turn => {
      const fold = folds.get(turn.seq);
      if (!fold) throw new Error('conversation: turn has no fold');
      return turn.entries.map(entry => <HistoryMessage key={`${turn.seq}:${entry.item.seq}`} entry={entry} fold={fold} />);
    })}</div>
  </ReadingContext.Provider>;
}
