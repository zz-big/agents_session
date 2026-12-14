import { directions, itemKinds, type AttachmentRef, type Direction, type HistoryItem, type ItemKind, type ToolCall } from '../../../domain/history.ts';
import type { ActiveHistory, StreamState } from './history.ts';

export function exhausted(history: ActiveHistory, kind: ItemKind): boolean {
  return history.older[kind].status === 'complete' && history.newer[kind].status === 'complete';
}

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
        view = { status: exhausted(history, 'tool_result') ? 'missing' : 'not-loaded', itemSeq: call.resultItemSeq };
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
      entry = { type: 'result', item, relation: exhausted(history, 'tool_call') ? 'unlinked' : 'unresolved', attachments: attachedTo(identity) };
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

function started(history: ActiveHistory, kind: ItemKind): boolean {
  return (history.anchor !== 0 && history.older[kind].status !== 'unloaded') || (history.anchor !== null && history.newer[kind].status !== 'unloaded');
}

function loadable(state: StreamState): boolean { return state.status === 'ready' || state.status === 'unloaded'; }

export type Coverage = Readonly<{ low: number; high: number; older: readonly ItemKind[]; newer: readonly ItemKind[] }>;

export function coverage(history: ActiveHistory, showProcess: boolean): Coverage {
  const anchor = history.anchor ?? Number.POSITIVE_INFINITY;
  const kinds = (showProcess ? [...conversationKinds, ...processKinds] : [...conversationKinds]).filter(kind => started(history, kind));
  const lows = new Map<ItemKind, number>(), highs = new Map<ItemKind, number>();
  for (const kind of kinds) {
    let oldest = Number.POSITIVE_INFINITY, newest = Number.NEGATIVE_INFINITY;
    for (const item of history.items) {
      if (item.kind !== kind) continue;
      if (item.turnSeq < anchor) oldest = Math.min(oldest, item.turnSeq);
      else newest = Math.max(newest, item.turnSeq);
    }
    lows.set(kind, history.older[kind].status === 'complete' ? Number.NEGATIVE_INFINITY : Number.isFinite(oldest) ? oldest : anchor - 1);
    highs.set(kind, history.newer[kind].status === 'complete' ? Number.POSITIVE_INFINITY : Number.isFinite(newest) ? newest : anchor);
  }
  const low = Math.max(Number.NEGATIVE_INFINITY, ...lows.values()), high = Math.min(Number.POSITIVE_INFINITY, ...highs.values());
  return Object.freeze({
    low, high,
    older: Object.freeze(kinds.filter(kind => lows.get(kind) === low && loadable(history.older[kind]))),
    newer: Object.freeze(kinds.filter(kind => highs.get(kind) === high && loadable(history.newer[kind]))),
  });
}

export function projectReading(history: ActiveHistory | null, showProcess: boolean) {
  if (!history) return { turns: [] as readonly TimelineTurn[], loading: true, errors: [] as readonly { kind: string; direction: Direction; error: Error }[], hasOlder: false, hasNewer: false, older: [] as readonly ItemKind[], newer: [] as readonly ItemKind[], empty: false };
  const covered = coverage(history, showProcess);
  const turns = Object.freeze(buildTimeline(history).filter(turn => turn.seq > covered.low && turn.seq < covered.high).flatMap(turn => {
    const entries = turn.entries.filter(entry => showProcess || (entry.item.kind !== 'reasoning' && entry.type !== 'result'));
    return entries.length ? [Object.freeze({ seq: turn.seq, entries: Object.freeze(entries) })] : [];
  }));
  const streams = directions.flatMap(direction => Object.entries(history[direction]).map(([kind, stream]) => ({ kind, direction, stream })));
  const errors = Object.freeze(streams.flatMap(({ kind, direction, stream }) => stream.status === 'error' ? [{ kind, direction, error: stream.error }] : []));
  const requested = itemKinds.some(kind => started(history, kind));
  const loading = !requested || streams.some(({ stream }) => stream.status === 'loading');
  const hasOlder = covered.older.length > 0, hasNewer = covered.newer.length > 0;
  return { turns, loading, errors, hasOlder, hasNewer, older: covered.older, newer: covered.newer, empty: turns.length === 0 && !loading && !hasOlder && !hasNewer && errors.length === 0 };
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
