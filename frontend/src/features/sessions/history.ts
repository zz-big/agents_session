// History owns one session's loaded facts and independent per-kind cursors.
// These are frontend domain values, not a Go wire-format declaration.
export const itemKinds = [
  'user_message', 'assistant_message', 'reasoning',
  'tool_call', 'tool_result', 'compaction',
] as const;
export type ItemKind = typeof itemKinds[number];
export type SessionIdentity = Readonly<{ agent: string; nativeId: string }>;
export type HistoryLocation = Readonly<{
  session: SessionIdentity;
  position: Readonly<{ turnSeq: number; itemSeq: number }> | null;
}>;
export type HistoryItem = Readonly<{
  session: SessionIdentity;
  turnSeq: number;
  seq: number;
  kind: ItemKind;
  text: string | null;
}>;
export type ToolCall = Readonly<{
  session: SessionIdentity;
  turnSeq: number;
  itemSeq: number;
  name: string;
  argSummary: string | null;
  resultItemSeq: number | null;
  ok: boolean | null;
}>;
export type HistoryPage = Readonly<{
  items: readonly HistoryItem[];
  toolCalls: readonly ToolCall[];
  next: string;
}>;
export type PageRequest = Readonly<{
  session: SessionIdentity;
  fromTurn: number;
  kind: ItemKind;
  cursor: string;
}>;
export type PageLoader = (request: PageRequest, signal: AbortSignal) => Promise<HistoryPage>;
export type StreamState =
  | Readonly<{ status: 'unloaded'; cursor: '' }>
  | Readonly<{ status: 'loading' | 'ready'; cursor: string }>
  | Readonly<{ status: 'error'; cursor: string; error: Error }>
  | Readonly<{ status: 'complete' }>;
export type ActiveHistory = Readonly<{
  status: 'active';
  session: SessionIdentity;
  fromTurn: number;
  streams: Readonly<Record<ItemKind, StreamState>>;
  items: readonly HistoryItem[];
  toolCalls: readonly ToolCall[];
}>;
export type HistorySnapshot = ActiveHistory | Readonly<{ status: 'disposed' }>;
export interface History {
  getSnapshot(): HistorySnapshot;
  loadMore(kind: ItemKind): Promise<void>;
  // Refresh discards every cursor and coverage fact, including completed kinds.
  // Superseded responses are intentionally ignored even if the loader cannot abort.
  refresh(fromTurn?: number): void;
  dispose(): void;
}

function position(value: number): void {
  if (!Number.isSafeInteger(value) || value < 0) throw new Error('history: invalid position');
}
function copySession(value: SessionIdentity): SessionIdentity {
  if (!value || typeof value.agent !== 'string' || !value.agent || typeof value.nativeId !== 'string' || !value.nativeId) {
    throw new Error('history: invalid session identity');
  }
  return Object.freeze({ agent: value.agent, nativeId: value.nativeId });
}
function sameSession(a: SessionIdentity, b: SessionIdentity): boolean {
  return a.agent === b.agent && a.nativeId === b.nativeId;
}
function itemKey(turn: number, seq: number): string { return `${turn}:${seq}`; }
function order(a: { turnSeq: number; seq: number }, b: { turnSeq: number; seq: number }): number {
  return a.turnSeq - b.turnSeq || a.seq - b.seq;
}

// Validation is atomic: no accepted record escapes into the owner until the
// whole page satisfies the session, kind and range requested at the boundary.
function acceptPage(page: HistoryPage, request: PageRequest): HistoryPage {
  if (!page || !Array.isArray(page.items) || !Array.isArray(page.toolCalls) || typeof page.next !== 'string') {
    throw new Error('history: malformed page');
  }
  const items = page.items.map(value => {
    position(value.turnSeq); position(value.seq);
    if (!sameSession(copySession(value.session), request.session)) throw new Error('history: item from another session');
    if (value.kind !== request.kind) throw new Error('history: item kind differs from query');
    if (value.turnSeq < request.fromTurn) throw new Error('history: item precedes requested position');
    if (value.text !== null && typeof value.text !== 'string') throw new Error('history: invalid item text');
    return Object.freeze({ session: request.session, turnSeq: value.turnSeq, seq: value.seq, kind: value.kind, text: value.text });
  });
  const positions = new Set(items.filter(item => item.kind === 'tool_call').map(item => itemKey(item.turnSeq, item.seq)));
  const toolCalls = page.toolCalls.map(value => {
    position(value.turnSeq); position(value.itemSeq);
    if (value.resultItemSeq !== null) position(value.resultItemSeq);
    if (!sameSession(copySession(value.session), request.session)) throw new Error('history: tool from another session');
    if (!positions.has(itemKey(value.turnSeq, value.itemSeq))) throw new Error('history: tool metadata outside returned calls');
    if (typeof value.name !== 'string' || (value.argSummary !== null && typeof value.argSummary !== 'string') || (value.ok !== null && typeof value.ok !== 'boolean')) {
      throw new Error('history: invalid tool metadata');
    }
    return Object.freeze({ session: request.session, turnSeq: value.turnSeq, itemSeq: value.itemSeq, name: value.name, argSummary: value.argSummary, resultItemSeq: value.resultItemSeq, ok: value.ok });
  });
  return { items, toolCalls, next: page.next };
}

export function createHistory(identity: SessionIdentity, loadPage: PageLoader): History {
  const session = copySession(identity);
  const items = new Map<string, HistoryItem>();
  const tools = new Map<string, ToolCall>();
  const streams = new Map<ItemKind, StreamState>();
  const seenCursors = new Map<ItemKind, Set<string>>();
  type Pending = { controller: AbortController; promise: Promise<void> };
  const pending = new Map<ItemKind, Pending>();
  let generation = 0, fromTurn = 0, disposed = false;
  let snapshot: HistorySnapshot | null = null;

  function ensureActive(): void { if (disposed) throw new Error('history: reader disposed'); }
  function reset(): void {
    generation++;
    for (const entry of pending.values()) entry.controller.abort();
    pending.clear(); items.clear(); tools.clear(); streams.clear(); seenCursors.clear();
    for (const kind of itemKinds) {
      streams.set(kind, Object.freeze({ status: 'unloaded', cursor: '' }));
      seenCursors.set(kind, new Set());
    }
    snapshot = null;
  }
  function stateOf(kind: ItemKind): StreamState {
    const state = streams.get(kind);
    if (!state) throw new Error('history: invalid item kind');
    return state;
  }
  function setState(kind: ItemKind, value: StreamState): void {
    streams.set(kind, Object.freeze(value)); snapshot = null;
  }
  function getSnapshot(): HistorySnapshot {
    if (snapshot) return snapshot;
    if (disposed) return snapshot = Object.freeze({ status: 'disposed' });
    return snapshot = Object.freeze({
      status: 'active', session, fromTurn,
      streams: Object.freeze(Object.fromEntries(streams)) as Readonly<Record<ItemKind, StreamState>>,
      items: Object.freeze([...items.values()].sort(order)),
      toolCalls: Object.freeze([...tools.values()].sort((a, b) => a.turnSeq - b.turnSeq || a.itemSeq - b.itemSeq)),
    });
  }
  async function read(kind: ItemKind, request: PageRequest, epoch: number, controller: AbortController): Promise<void> {
    try {
      const response = await loadPage(request, controller.signal);
      if (epoch !== generation) return;
      const page = acceptPage(response, request);
      const seen = seenCursors.get(kind)!;
      if (page.next && (page.next === request.cursor || seen.has(page.next))) throw new Error('history: repeated cursor');
      for (const value of page.items) {
        const key = itemKey(value.turnSeq, value.seq);
        items.set(key, value);
        // The new page owns a complete replacement, including absent metadata.
        tools.delete(key);
      }
      for (const value of page.toolCalls) tools.set(itemKey(value.turnSeq, value.itemSeq), value);
      if (page.next) seen.add(page.next);
      setState(kind, page.next ? { status: 'ready', cursor: page.next } : { status: 'complete' });
    } catch (cause) {
      if (epoch !== generation) return;
      const detail = cause instanceof Error ? cause.message : 'non-Error rejection';
      const error = new Error(`history: read ${kind}: ${detail}`, { cause });
      setState(kind, { status: 'error', cursor: request.cursor, error });
      throw error;
    } finally {
      if (epoch === generation) pending.delete(kind);
    }
  }
  function loadMore(kind: ItemKind): Promise<void> {
    ensureActive();
    const state = stateOf(kind);
    if (state.status === 'complete') return Promise.resolve();
    const previous = pending.get(kind);
    if (previous) return previous.promise;
    const request = Object.freeze({ session, kind, fromTurn, cursor: state.cursor });
    const controller = new AbortController();
    let resolve!: () => void, reject!: (cause: unknown) => void;
    const promise = new Promise<void>((yes, no) => { resolve = yes; reject = no; });
    pending.set(kind, { controller, promise });
    setState(kind, { status: 'loading', cursor: state.cursor });
    // Install ownership before calling the external boundary, which may throw
    // synchronously. A synchronous error must still release the in-flight slot.
    void read(kind, request, generation, controller).then(resolve, reject);
    return promise;
  }
  reset();
  return {
    getSnapshot, loadMore,
    refresh(nextFromTurn = 0) { ensureActive(); position(nextFromTurn); fromTurn = nextFromTurn; reset(); },
    dispose() { if (!disposed) { reset(); disposed = true; snapshot = null; } },
  };
}
