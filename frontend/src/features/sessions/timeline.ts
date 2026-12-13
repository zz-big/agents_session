import type { ActiveHistory, HistoryItem, ToolCall } from './history.ts';

type ResultView =
  | Readonly<{ status: 'unknown' }>
  | Readonly<{ status: 'not-loaded' | 'missing'; itemSeq: number }>
  | Readonly<{ status: 'loaded'; item: HistoryItem }>;
export type TimelineEntry =
  | Readonly<{ type: 'item'; item: HistoryItem }>
  | Readonly<{ type: 'tool'; item: HistoryItem; call: ToolCall | null; result: ResultView }>
  | Readonly<{ type: 'result'; item: HistoryItem; relation: 'unresolved' | 'unlinked' }>;
export type TimelineTurn = Readonly<{ seq: number; entries: readonly TimelineEntry[] }>;

// Association uses only the explicit same-turn result identity. Completion
// describes read coverage, never tool execution or success.
export function buildTimeline(history: ActiveHistory): readonly TimelineTurn[] {
  const key = (turn: number, seq: number) => `${turn}:${seq}`;
  const items = new Map(history.items.map(item => [key(item.turnSeq, item.seq), item]));
  const calls = new Map(history.toolCalls.map(call => [key(call.turnSeq, call.itemSeq), call]));
  const linked = new Set<string>();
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
      entry = { type: 'tool', item, call: calls.get(identity) ?? null, result: resultViews.get(identity)! };
    } else if (item.kind === 'tool_result') {
      entry = { type: 'result', item, relation: history.streams.tool_call.status === 'complete' ? 'unlinked' : 'unresolved' };
    } else {
      entry = { type: 'item', item };
    }
    const entries = turns.get(item.turnSeq) ?? [];
    entries.push(Object.freeze(entry)); turns.set(item.turnSeq, entries);
  }
  return Object.freeze([...turns].sort(([a], [b]) => a - b).map(([seq, entries]) => Object.freeze({ seq, entries: Object.freeze(entries) })));
}

export const conversationKinds = ['user_message', 'assistant_message', 'tool_call', 'compaction'] as const;
export const processKinds = ['reasoning', 'tool_result'] as const;

// Hidden process entries do not create empty turns or suppress the empty
// view. Every requested stream still reports failures, including a tool
// result opened individually while full-process mode is off.
export function projectReading(history: ActiveHistory | null, showProcess: boolean) {
  if (!history) return { turns: [] as readonly TimelineTurn[], loading: true, errors: [] as readonly { kind: string; error: Error }[], hasMore: false, empty: false };
  const turns = Object.freeze(buildTimeline(history).flatMap(turn => {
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
