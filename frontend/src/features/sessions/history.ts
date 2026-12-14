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
export const attachmentKinds = ['image', 'document', 'file'] as const;
export type AttachmentKind = typeof attachmentKinds[number];
export type AttachmentRef = Readonly<{
  session: SessionIdentity;
  turnSeq: number;
  itemSeq: number;
  index: number;
  kind: AttachmentKind;
  name: string | null;
  mediaType: string;
  bytes: number;
  stored: boolean;
  path: string | null;
  openable: boolean;
}>;
export type HistoryPage = Readonly<{
  items: readonly HistoryItem[];
  toolCalls: readonly ToolCall[];
  attachments: readonly AttachmentRef[];
  next: string;
}>;
export type Direction = 'older' | 'newer';
export const directions: readonly Direction[] = ['older', 'newer'];
export type PageRequest = Readonly<{
  session: SessionIdentity;
  anchor: number | null;
  direction: Direction;
  kind: ItemKind;
  cursor: string;
}>;
export type PageLoader = (request: PageRequest, signal: AbortSignal) => Promise<HistoryPage>;
export type StreamState =
  | Readonly<{ status: 'unloaded'; cursor: '' }>
  | Readonly<{ status: 'loading' | 'ready'; cursor: string }>
  | Readonly<{ status: 'error'; cursor: string; error: Error }>
  | Readonly<{ status: 'complete' }>;
export type Streams = Readonly<Record<ItemKind, StreamState>>;
export type ActiveHistory = Readonly<{
  status: 'active';
  session: SessionIdentity;
  anchor: number | null;
  older: Streams;
  newer: Streams;
  items: readonly HistoryItem[];
  toolCalls: readonly ToolCall[];
  attachments: readonly AttachmentRef[];
}>;
export type HistorySnapshot = ActiveHistory | Readonly<{ status: 'disposed' }>;
export interface History {
  getSnapshot(): HistorySnapshot;
  loadMore(kind: ItemKind, direction?: Direction): Promise<void>;
  refresh(anchor?: number | null): void;
  dispose(): void;
}

function position(value: number | null): void {
  if (value !== null && (!Number.isSafeInteger(value) || value < 0)) throw new Error('history: invalid position');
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

function acceptPage(page: HistoryPage, request: PageRequest): HistoryPage {
  const items = page.items.map(value => {
    if (!sameSession(value.session, request.session)) throw new Error('history: item from another session');
    if (value.kind !== request.kind) throw new Error('history: item kind differs from query');
    if (request.anchor !== null && request.direction === 'newer' && value.turnSeq < request.anchor) throw new Error('history: item precedes requested position');
    if (request.anchor !== null && request.direction === 'older' && value.turnSeq >= request.anchor) throw new Error('history: item follows requested position');
    return Object.freeze({ session: request.session, turnSeq: value.turnSeq, seq: value.seq, kind: value.kind, text: value.text });
  });
  const positions = new Set(items.filter(item => item.kind === 'tool_call').map(item => itemKey(item.turnSeq, item.seq)));
  const toolCalls = page.toolCalls.map(value => {
    if (!sameSession(value.session, request.session)) throw new Error('history: tool from another session');
    if (!positions.has(itemKey(value.turnSeq, value.itemSeq))) throw new Error('history: tool metadata outside returned calls');
    return Object.freeze({ session: request.session, turnSeq: value.turnSeq, itemSeq: value.itemSeq, name: value.name, argSummary: value.argSummary, resultItemSeq: value.resultItemSeq, ok: value.ok });
  });
  const returned = new Set(items.map(item => itemKey(item.turnSeq, item.seq)));
  const attachments = page.attachments.map(value => {
    if (!sameSession(value.session, request.session)) throw new Error('history: attachment from another session');
    if (!returned.has(itemKey(value.turnSeq, value.itemSeq))) throw new Error('history: attachment outside returned items');
    return Object.freeze({ session: request.session, turnSeq: value.turnSeq, itemSeq: value.itemSeq, index: value.index, kind: value.kind, name: value.name, mediaType: value.mediaType, bytes: value.bytes, stored: value.stored, path: value.path, openable: value.openable });
  });
  return { items, toolCalls, attachments, next: page.next };
}

export function createHistory(identity: SessionIdentity, loadPage: PageLoader): History {
  const session = copySession(identity);
  const items = new Map<string, HistoryItem>();
  const tools = new Map<string, ToolCall>();
  const attached = new Map<string, readonly AttachmentRef[]>();
  const streams: Record<Direction, Map<ItemKind, StreamState>> = { older: new Map(), newer: new Map() };
  const seenCursors = new Map<string, Set<string>>();
  type Pending = { controller: AbortController; promise: Promise<void> };
  const pending = new Map<string, Pending>();
  let generation = 0, anchor: number | null = 0, disposed = false;
  let snapshot: HistorySnapshot | null = null;

  function ensureActive(): void { if (disposed) throw new Error('history: reader disposed'); }
  function reset(): void {
    generation++;
    for (const entry of pending.values()) entry.controller.abort();
    pending.clear(); items.clear(); tools.clear(); attached.clear(); seenCursors.clear();
    for (const direction of directions) {
      streams[direction].clear();
      for (const kind of itemKinds) {
        const nothing = direction === 'newer' ? anchor === null : anchor === 0;
        streams[direction].set(kind, Object.freeze(nothing ? { status: 'complete' } : { status: 'unloaded', cursor: '' }));
        seenCursors.set(streamKey(direction, kind), new Set());
      }
    }
    snapshot = null;
  }
  function streamKey(direction: Direction, kind: ItemKind): string { return `${direction}:${kind}`; }
  function stateOf(direction: Direction, kind: ItemKind): StreamState {
    const state = streams[direction]?.get(kind);
    if (!state) throw new Error(streams[direction] ? 'history: invalid item kind' : 'history: invalid direction');
    return state;
  }
  function setState(direction: Direction, kind: ItemKind, value: StreamState): void {
    streams[direction].set(kind, Object.freeze(value)); snapshot = null;
  }
  function getSnapshot(): HistorySnapshot {
    if (snapshot) return snapshot;
    if (disposed) return snapshot = Object.freeze({ status: 'disposed' });
    return snapshot = Object.freeze({
      status: 'active', session, anchor,
      older: Object.freeze(Object.fromEntries(streams.older)) as Streams,
      newer: Object.freeze(Object.fromEntries(streams.newer)) as Streams,
      items: Object.freeze([...items.values()].sort(order)),
      toolCalls: Object.freeze([...tools.values()].sort((a, b) => a.turnSeq - b.turnSeq || a.itemSeq - b.itemSeq)),
      attachments: Object.freeze([...attached.values()].flat().sort((a, b) => a.turnSeq - b.turnSeq || a.itemSeq - b.itemSeq || a.index - b.index)),
    });
  }
  async function read(request: PageRequest, epoch: number, controller: AbortController): Promise<void> {
    const { kind, direction } = request, key = streamKey(direction, kind);
    try {
      const response = await loadPage(request, controller.signal);
      if (epoch !== generation) return;
      const page = acceptPage(response, request);
      const seen = seenCursors.get(key)!;
      if (page.next && (page.next === request.cursor || seen.has(page.next))) throw new Error('history: repeated cursor');
      for (const value of page.items) {
        const key = itemKey(value.turnSeq, value.seq);
        items.set(key, value);
        tools.delete(key);
        attached.delete(key);
      }
      for (const value of page.attachments) {
        const key = itemKey(value.turnSeq, value.itemSeq);
        attached.set(key, Object.freeze([...(attached.get(key) ?? []), value]));
      }
      for (const value of page.toolCalls) tools.set(itemKey(value.turnSeq, value.itemSeq), value);
      if (page.next) seen.add(page.next);
      setState(direction, kind, page.next ? { status: 'ready', cursor: page.next } : { status: 'complete' });
    } catch (cause) {
      if (epoch !== generation) return;
      const detail = cause instanceof Error ? cause.message : 'non-Error rejection';
      const error = new Error(`history: read ${direction} ${kind}: ${detail}`, { cause });
      setState(direction, kind, { status: 'error', cursor: request.cursor, error });
      throw error;
    } finally {
      if (epoch === generation) pending.delete(key);
    }
  }
  function loadMore(kind: ItemKind, direction: Direction = 'newer'): Promise<void> {
    ensureActive();
    const state = stateOf(direction, kind);
    if (state.status === 'complete') return Promise.resolve();
    const key = streamKey(direction, kind);
    const previous = pending.get(key);
    if (previous) return previous.promise;
    const request = Object.freeze({ session, anchor, direction, kind, cursor: state.cursor });
    const controller = new AbortController();
    let resolve!: () => void, reject!: (cause: unknown) => void;
    const promise = new Promise<void>((yes, no) => { resolve = yes; reject = no; });
    pending.set(key, { controller, promise });
    setState(direction, kind, { status: 'loading', cursor: state.cursor });
    void read(request, generation, controller).then(resolve, reject);
    return promise;
  }
  reset();
  return {
    getSnapshot, loadMore,
    refresh(nextAnchor: number | null = 0) { ensureActive(); position(nextAnchor); anchor = nextAnchor; reset(); },
    dispose() { if (!disposed) { reset(); disposed = true; snapshot = null; } },
  };
}
