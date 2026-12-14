import './conversation.css';
import { createContext, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import {
  ActionBarPrimitive, AssistantRuntimeProvider, MessagePartPrimitive, MessagePrimitive,
  ThreadPrimitive, getExternalStoreMessages, useAuiState, useExternalStoreRuntime,
} from '@assistant-ui/react';
import { useActionBarCopy } from '@assistant-ui/core/react';
import { Collapsible } from 'radix-ui';
import { format, labels } from '../../../lib/i18n.ts';
import { Icon } from '../../../components/ui/Icon.tsx';
import type { HistoryLocation } from '../../../domain/history.ts';
import { foldTurn, type TimelineEntry, type TimelineTurn, type TurnFold } from '../model/timeline.ts';
import { assistantMessage } from './assistant-message.ts';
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
type ReadingEntry = Readonly<{ entry: TimelineEntry; fold: TurnFold }>;
const convertEntry = (value: ReadingEntry) => assistantMessage(value.entry);
function useEntry() {
  return useAuiState(state => {
    const originals = getExternalStoreMessages<ReadingEntry>(state.message);
    if (originals.length !== 1 || !originals[0]) throw new Error('conversation: original entry identity was lost');
    return originals[0];
  });
}
function PlainText() { return <MessagePartPrimitive.Text component="div" className="message-text" smooth={false} />; }

function Disclosure({ title, children, onOpen, resultSeq, className }: {
  title: ReactNode; children: ReactNode; onOpen?: () => void; resultSeq?: number; className?: string;
}) {
  const { entry } = useEntry(), { target } = useReading();
  const targeted = target?.turnSeq === entry.item.turnSeq &&
    (target.itemSeq === entry.item.seq || target.itemSeq === resultSeq);
  useEffect(() => { if (targeted) onOpen?.(); }, [targeted, onOpen]);
  return <Collapsible.Root className={'history-disclosure' + (className ? ` ${className}` : '')} defaultOpen={targeted} onOpenChange={open => { if (open) onOpen?.(); }}>
    <Collapsible.Trigger className="history-disclosure-trigger"><Icon name="chevron" />{title}</Collapsible.Trigger>
    <Collapsible.Content className="history-disclosure-content">{children}</Collapsible.Content>
  </Collapsible.Root>;
}
function Reasoning() {
  return <Disclosure title={labels.reasoning}><MessageContent /></Disclosure>;
}
function HistoryTool() {
  const { entry } = useEntry(), { loadResults, attachments } = useReading();
  if (entry.type !== 'tool') throw new Error('conversation: tool part has no tool entry');
  const result = entry.result, call = entry.call;
  const args = call?.argSummary ?? entry.item.text;
  return <Disclosure className="tool-step" title={<><span className="tool-name">{call ? toolLabel(call.name) : labels.result}</span>
    <span className="tool-summary">{toolDetail(args)}</span>
    {call?.ok === false && <small className="tool-failed">{labels.failed}</small>}</>}
    resultSeq={resultSeq(entry)}
    onOpen={result.status === 'not-loaded' ? loadResults : undefined}>
    {args && <pre className="tool-arguments">{args}</pre>}
    {result.status === 'loaded' ? <pre data-position={positionValue({ turnSeq: result.item.turnSeq, itemSeq: result.item.seq })}>{result.item.text ?? labels.unknownText}</pre> :
      <p className="muted">{result.status === 'not-loaded' ? <button onClick={loadResults}>{labels.resultUnloaded} · {labels.loadMore}</button> :
        result.status === 'missing' ? labels.resultMissing : labels.resultUnknown}</p>}
    <Attachments attachments={entry.attachments} access={attachments} />
  </Disclosure>;
}
function ReplyActions() {
  const [failed, setFailed] = useState(false);
  const { copy, disabled, isCopied } = useActionBarCopy({ copyToClipboard: async text => {
    try { await navigator.clipboard.writeText(text); setFailed(false); }
    catch (cause) { setFailed(true); throw cause; }
  } });
  return <ActionBarPrimitive.Root className="reply-actions">
    <button className="copy-reply" disabled={disabled} onClick={copy} aria-live="polite" title={labels.copy}>
      <Icon name={isCopied ? 'check' : 'copy'} /><span>{failed ? labels.copyFailed : isCopied ? labels.copied : labels.copy}</span>
    </button>
  </ActionBarPrimitive.Root>;
}
function processSummary(fold: TurnFold): string {
  const parts: string[] = [];
  if (fold.tools) parts.push(format(labels.foldTools, { n: fold.tools }));
  if (fold.notes) parts.push(format(labels.foldNotes, { n: fold.notes }));
  if (fold.reasoning) parts.push(format(labels.foldReasoning, { n: fold.reasoning }));
  if (fold.compactions) parts.push(labels.foldCompaction);
  return parts.join(' · ') || labels.foldOther;
}
const parts = { Text: MessageContent, Reasoning, tools: { Fallback: HistoryTool } };
const plainParts = { Text: PlainText };
function HistoryMessage() {
  const { entry, fold } = useEntry(), { item } = entry;
  const { expanded, toggle, attachments } = useReading();
  const user = item.kind === 'user_message';
  const inProcess = fold.process.has(item.seq);
  const open = expanded.has(item.turnSeq);
  const first = inProcess && Math.min(...fold.process) === item.seq;
  const toggleRow = first && <button className="process-toggle" aria-expanded={open} onClick={() => toggle(item.turnSeq)}>
    <Icon name="chevron" /><span>{processSummary(fold)}</span>
  </button>;
  if (inProcess && !open) return <div className="process-fold" data-turn={item.turnSeq}>{toggleRow}</div>;
  let content: ReactNode;
  if (entry.type === 'result') content = <Disclosure title={`${labels.result} · ${entry.relation === 'unresolved' ? labels.unresolved : labels.unlinked}`}>
    <MessagePrimitive.Parts components={plainParts} />
    <Attachments attachments={entry.attachments} access={attachments} />
  </Disclosure>;
  else if (item.kind === 'compaction') content = <Disclosure title={labels.compaction}><MessagePrimitive.Parts components={parts} /></Disclosure>;
  else if (!(user && item.text === '' && entry.attachments.length > 0)) content = <MessagePrimitive.Parts components={user ? plainParts : parts} />;
  const reply = item.seq === fold.reply;
  return <>
    {toggleRow}
    <MessagePrimitive.Root data-turn={item.turnSeq} data-position={positionValue({ turnSeq: item.turnSeq, itemSeq: item.seq })}
      className={user ? turnHeadClass : reply ? 'assistant-message' : 'process-message'}>
      {content}
      {entry.type === 'item' && <Attachments attachments={entry.attachments} access={attachments} />}
      {reply && item.text !== null && <ReplyActions />}
    </MessagePrimitive.Root>
  </>;
}
const messageComponents = { Message: HistoryMessage };
function resultSeq(entry: TimelineEntry): number | undefined {
  if (entry.type !== 'tool') return undefined;
  return entry.result.status === 'loaded' ? entry.result.item.seq : 'itemSeq' in entry.result ? entry.result.itemSeq : undefined;
}
function targetInProcess(turns: readonly TimelineTurn[], folds: ReadonlyMap<number, TurnFold>, target: NonNullable<HistoryLocation['position']>): boolean {
  const turn = turns.find(candidate => candidate.seq === target.turnSeq), fold = folds.get(target.turnSeq);
  if (!turn || !fold) return false;
  return turn.entries.some(entry => fold.process.has(entry.item.seq) && (entry.item.seq === target.itemSeq || resultSeq(entry) === target.itemSeq));
}
async function rejectSend(): Promise<never> { throw new Error('conversation: history is read-only'); }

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
  const messages = useMemo(() => turns.flatMap(turn => {
    const fold = folds.get(turn.seq);
    if (!fold) throw new Error('conversation: turn has no fold');
    return turn.entries.map((entry): ReadingEntry => ({ entry, fold }));
  }), [turns, folds]);
  const runtime = useExternalStoreRuntime({ messages, convertMessage: convertEntry, isRunning: false, isDisabled: true, onNew: rejectSend });
  const reading = useMemo<Reading>(() => ({
    loadResults, target, expanded, attachments,
    toggle: turn => setExpanded(previous => { const next = new Set(previous); if (next.has(turn)) next.delete(turn); else next.add(turn); return next; }),
  }), [loadResults, target, expanded, attachments]);
  return <AssistantRuntimeProvider runtime={runtime}>
    <ReadingContext.Provider value={reading}>
      <ThreadPrimitive.Root><ThreadPrimitive.Messages components={messageComponents} /></ThreadPrimitive.Root>
    </ReadingContext.Provider>
  </AssistantRuntimeProvider>;
}
