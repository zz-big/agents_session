import type { ActiveHistory, AttachmentRef, HistoryItem, ItemKind, ToolCall } from './history.ts';

type ResultView =
  | Readonly<{ status: 'unknown' }>
  | Readonly<{ status: 'not-loaded' | 'missing'; itemSeq: number }>
  | Readonly<{ status: 'loaded'; item: HistoryItem }>;
type Attached = Readonly<{ attachments: readonly AttachmentRef[] }>;
export type TimelineEntry = Attached & (
  | Readonly<{ type: 'item'; item: HistoryItem }>
  | Readonly<{ type: 'tool'; item: HistoryItem; call: ToolCall | null; result: ResultView }>
  | Readonly<{ type: 'result'; item: HistoryItem; relation: 'unresolved' | 'unlinked' }>);
export type TimelineTurn = Readonly<{ seq: number; entries: readonly TimelineEntry[] }>;

export function buildTimeline(history: ActiveHistory): readonly TimelineTurn[] {
  const key = (turn: number, seq: number) => `${turn}:${seq}`;
  const items = new Map(history.items.map(item => [key(item.turnSeq, item.seq), item]));
  const calls = new Map(history.toolCalls.map(call => [key(call.turnSeq, call.itemSeq), call]));
  const linked = new Set<string>();
  const attachments = new Map<string, AttachmentRef[]>();
  for (const value of history.attachments) {
    const identity = key(value.turnSeq, value.itemSeq);
    attachments.set(identity, [...(attachments.get(identity) ?? []), value]);
  }
  const attachedTo = (...keys: string[]) => Object.freeze(keys.flatMap(identity => attachments.get(identity) ?? []));
  const resultViews = new Map<string, ResultView>();
  for (const item of history.items) {
    if (item.kind !== 'tool_call') continue;
    const identity = key(item.turnSeq, item.seq), call = calls.get(identity);
    let view: ResultView = { status: 'unknown' };
    if (call && call.resultItemSeq !== null) {
      const resultKey = key(item.turnSeq, call.resultItemSeq), result = items.get(resultKey);
      if (result?.kind === 'tool_result') {
        view = { status: 'loaded', item: result }; linked.add(resultKey);
      } else {
        view = { status: history.streams.tool_result.status === 'complete' ? 'missing' : 'not-loaded', itemSeq: call.resultItemSeq };
      }
    }
    resultViews.set(identity, Object.freeze(view));
  }
  const turns = new Map<number, TimelineEntry[]>();
  for (const item of history.items) {
    const identity = key(item.turnSeq, item.seq);
    if (item.kind === 'tool_result' && linked.has(identity)) continue;
    let entry: TimelineEntry;
    if (item.kind === 'tool_call') {
      const result = resultViews.get(identity)!;
      entry = { type: 'tool', item, call: calls.get(identity) ?? null, result, attachments: attachedTo(identity, ...(result.status === 'loaded' ? [key(item.turnSeq, result.item.seq)] : [])) };
    } else if (item.kind === 'tool_result') {
      entry = { type: 'result', item, relation: history.streams.tool_call.status === 'complete' ? 'unlinked' : 'unresolved', attachments: attachedTo(identity) };
    } else {
      entry = { type: 'item', item, attachments: attachedTo(identity) };
    }
    const entries = turns.get(item.turnSeq) ?? [];
    entries.push(Object.freeze(entry)); turns.set(item.turnSeq, entries);
  }
  return Object.freeze([...turns].sort(([a], [b]) => a - b).map(([seq, entries]) => Object.freeze({ seq, entries: Object.freeze(entries) })));
}

export const conversationKinds = ['user_message', 'assistant_message', 'tool_call', 'compaction'] as const;
export const processKinds = ['reasoning', 'tool_result'] as const;

export function coveredFrontier(history: ActiveHistory, showProcess: boolean): number {
  let frontier = Number.POSITIVE_INFINITY;
  const kinds: readonly ItemKind[] = showProcess ? [...conversationKinds, ...processKinds] : conversationKinds;
  for (const kind of kinds) {
    const stream = history.streams[kind];
    if (stream.status === 'complete' || stream.status === 'unloaded') continue;
    let last = -1;
    for (const item of history.items) if (item.kind === kind && item.turnSeq > last) last = item.turnSeq;
    frontier = Math.min(frontier, last < 0 ? history.fromTurn : last);
  }
  return frontier;
}

export function projectReading(history: ActiveHistory | null, showProcess: boolean) {
  if (!history) return { turns: [] as readonly TimelineTurn[], loading: true, errors: [] as readonly { kind: string; error: Error }[], hasMore: false, empty: false };
  const frontier = coveredFrontier(history, showProcess);
  const turns = Object.freeze(buildTimeline(history).filter(turn => turn.seq < frontier).flatMap(turn => {
    const entries = turn.entries.filter(entry => showProcess || (entry.item.kind !== 'reasoning' && entry.type !== 'result'));
    return entries.length ? [Object.freeze({ seq: turn.seq, entries: Object.freeze(entries) })] : [];
  }));
  const streams = Object.entries(history.streams);
  const requested = streams.filter(([, stream]) => stream.status !== 'unloaded');
  const errors = Object.freeze(requested.flatMap(([kind, stream]) => stream.status === 'error' ? [{ kind, error: stream.error }] : []));
  const loading = requested.length === 0 || requested.some(([, stream]) => stream.status === 'loading');
  const hasMore = streams.some(([kind, stream]) => stream.status === 'ready' && (showProcess || kind !== 'reasoning'));
  return { turns, loading, errors, hasMore, empty: turns.length === 0 && !loading && !hasMore && errors.length === 0 };
}

export type TurnFold = Readonly<{ reply: number | null; process: ReadonlySet<number>; tools: number; notes: number; reasoning: number; compactions: number }>;
export function foldTurn(turn: TimelineTurn): TurnFold {
  let reply: number | null = null;
  for (const entry of turn.entries) if (entry.item.kind === 'assistant_message') reply = entry.item.seq;
  const process = new Set<number>();
  let tools = 0, notes = 0, reasoning = 0, compactions = 0;
  for (const entry of turn.entries) {
    const { kind, seq } = entry.item;
    if (kind === 'user_message' || seq === reply) continue;
    process.add(seq);
    if (entry.type === 'tool') tools++;
    else if (kind === 'assistant_message') notes++;
    else if (kind === 'reasoning') reasoning++;
    else if (kind === 'compaction') compactions++;
  }
  return Object.freeze({ reply, process, tools, notes, reasoning, compactions });
}
