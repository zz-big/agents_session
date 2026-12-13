import './conversation.css';
import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from 'react';
import {
  ActionBarPrimitive, AssistantRuntimeProvider, MessagePartPrimitive, MessagePrimitive,
  ThreadPrimitive, getExternalStoreMessages, useAuiState, useExternalStoreRuntime,
  type ToolCallMessagePartProps,
} from '@assistant-ui/react';
import { useActionBarCopy } from '@assistant-ui/core/react';
import { Collapsible } from 'radix-ui';
import labels from '../../../../i18n/desktop.zh-CN.json' with { type: 'json' };
import { Icon } from '../../components/ui/Icon.tsx';
import type { HistoryLocation } from './history.ts';
import type { TimelineEntry, TimelineTurn } from './timeline.ts';
import { assistantMessage } from './assistant-message.ts';
import { MessageContent } from './MessageContent.tsx';

type Reading = { loadResults: () => void; target: HistoryLocation['position'] };
const ReadingContext = createContext<Reading | null>(null);
function useReading() {
  const reading = useContext(ReadingContext);
  if (!reading) throw new Error('conversation: missing reading context');
  return reading;
}
function useEntry() {
  return useAuiState(state => {
    const originals = getExternalStoreMessages<TimelineEntry>(state.message);
    if (originals.length !== 1 || !originals[0]) throw new Error('conversation: original entry identity was lost');
    return originals[0];
  });
}
function PlainText() { return <MessagePartPrimitive.Text component="div" className="message-text" smooth={false} />; }

// Disclosure behavior, focus and accessibility are owned by Radix, as in the
// upstream assistant-ui elements. Only history-specific labels/data live here.
function Disclosure({ title, children, onOpen, resultSeq }: {
  title: ReactNode; children: ReactNode; onOpen?: () => void; resultSeq?: number;
}) {
  const entry = useEntry(), { target } = useReading();
  const targeted = target?.turnSeq === entry.item.turnSeq &&
    (target.itemSeq === entry.item.seq || target.itemSeq === resultSeq);
  useEffect(() => { if (targeted) onOpen?.(); }, [targeted, onOpen]);
  return <Collapsible.Root className="history-disclosure" defaultOpen={targeted} onOpenChange={open => { if (open) onOpen?.(); }}>
    <Collapsible.Trigger className="history-disclosure-trigger"><Icon name="chevron" />{title}</Collapsible.Trigger>
    <Collapsible.Content className="history-disclosure-content">{children}</Collapsible.Content>
  </Collapsible.Root>;
}
function Reasoning() {
  return <Disclosure title={labels.reasoning}><MessageContent /></Disclosure>;
}
function HistoryTool({ argsText }: ToolCallMessagePartProps) {
  const entry = useEntry(), { loadResults } = useReading();
  if (entry.type !== 'tool') throw new Error('conversation: tool part has no tool entry');
  const result = entry.result;
  return <Disclosure title={<><span>{entry.call?.name ?? labels.result}</span>
    <span className="tool-summary">{entry.call?.argSummary}</span>
    {entry.call && entry.call.ok !== null && <small>{entry.call.ok ? labels.succeeded : labels.failed}</small>}</>}
    resultSeq={result.status === 'loaded' ? result.item.seq : 'itemSeq' in result ? result.itemSeq : undefined}
    onOpen={result.status === 'not-loaded' ? loadResults : undefined}>
    {argsText && <pre className="tool-arguments">{argsText}</pre>}
    {result.status === 'loaded' ? <pre data-position={`${result.item.turnSeq}:${result.item.seq}`}>{result.item.text ?? labels.unknownText}</pre> :
      <p className="muted">{result.status === 'not-loaded' ? <button onClick={loadResults}>{labels.resultUnloaded} · {labels.loadMore}</button> :
        result.status === 'missing' ? labels.resultMissing : labels.resultUnknown}</p>}
  </Disclosure>;
}
function ReplyActions() {
  const [failed, setFailed] = useState(false);
  const { copy, disabled, isCopied } = useActionBarCopy({ copyToClipboard: async text => {
    try { await navigator.clipboard.writeText(text); setFailed(false); }
    catch (cause) { setFailed(true); throw cause; }
  } });
  return <ActionBarPrimitive.Root className="reply-actions">
    <button className="copy-reply" disabled={disabled} onClick={copy} aria-live="polite">
      {failed ? labels.copyFailed : isCopied ? labels.copied : labels.copy}
    </button>
  </ActionBarPrimitive.Root>;
}
const parts = { Text: MessageContent, Reasoning, tools: { Fallback: HistoryTool } };
const plainParts = { Text: PlainText };
function HistoryMessage() {
  const entry = useEntry(), { item } = entry;
  const user = item.kind === 'user_message';
  let content: ReactNode;
  if (entry.type === 'result') content = <Disclosure title={`${labels.result} · ${entry.relation === 'unresolved' ? labels.unresolved : labels.unlinked}`}>
    <MessagePrimitive.Parts components={plainParts} />
  </Disclosure>;
  else if (item.kind === 'compaction') content = <Disclosure title={labels.compaction}><MessagePrimitive.Parts components={parts} /></Disclosure>;
  else content = <MessagePrimitive.Parts components={user ? plainParts : parts} />;
  return <MessagePrimitive.Root data-turn={item.turnSeq} data-position={`${item.turnSeq}:${item.seq}`}
    className={user ? 'user-message' : item.kind === 'assistant_message' ? 'assistant-message' : 'process-message'}>
    {content}
    {item.kind === 'assistant_message' && item.text !== null && <ReplyActions />}
  </MessagePrimitive.Root>;
}
const messageComponents = { Message: HistoryMessage };
async function rejectSend(): Promise<never> { throw new Error('conversation: history is read-only'); }

export function Conversation({ turns, loadResults, target }: {
  turns: readonly TimelineTurn[]; loadResults: () => void; target: HistoryLocation['position'];
}) {
  const messages = useMemo(() => turns.flatMap(turn => turn.entries), [turns]);
  const runtime = useExternalStoreRuntime({ messages, convertMessage: assistantMessage, isRunning: false, isDisabled: true, onNew: rejectSend });
  return <AssistantRuntimeProvider runtime={runtime}>
    <ReadingContext.Provider value={{ loadResults, target }}>
      <ThreadPrimitive.Root><ThreadPrimitive.Messages components={messageComponents} /></ThreadPrimitive.Root>
    </ReadingContext.Provider>
  </AssistantRuntimeProvider>;
}
