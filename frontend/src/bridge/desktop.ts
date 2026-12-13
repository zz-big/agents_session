import type { ProjectGateway, ProjectSnapshot } from '../features/projects/projects.ts';
import type { PageLoader, SessionIdentity, ItemKind } from '../features/sessions/history.ts';
import { itemKinds } from '../features/sessions/history.ts';
import type { SessionSummary } from '../features/sessions/browser.ts';
import { searchTarget, type SearchHit } from '../features/search/search.ts';

export type SessionPage = Readonly<{ sessions: readonly SessionSummary[]; next: string }>;
export type SearchPage = Readonly<{ hits: readonly SearchHit[]; next: string }>;
export interface DesktopClient extends ProjectGateway {
  sessions(cursor: string, signal: AbortSignal): Promise<SessionPage>;
  summary(key: SessionIdentity, signal: AbortSignal): Promise<SessionSummary>;
  search(text: string, cursor: string, signal: AbortSignal): Promise<SearchPage>;
  loadPage: PageLoader;
}
export type Invoke = (method: string, args: readonly unknown[], signal: AbortSignal) => Promise<unknown>;
type NativeCall = Promise<unknown> & { cancelOn(signal: AbortSignal): NativeCall };
type Runtime = { Call: { ByName(method: string, ...args: readonly unknown[]): NativeCall } };
let runtime: Promise<Runtime> | undefined;
async function invoke(method: string, args: readonly unknown[], signal: AbortSignal): Promise<unknown> {
  signal.throwIfAborted();
  // This is Wails' bundled virtual asset endpoint, not a network service.
  const path = '/wails/runtime.js';
  runtime ??= import(/* @vite-ignore */ path) as Promise<Runtime>;
  let api: Runtime;
  try { api = await runtime; }
  catch (cause) { runtime = undefined; throw new Error('desktop: native runtime could not load', { cause }); }
  signal.throwIfAborted();
  try { return await api.Call.ByName(method, ...args).cancelOn(signal); }
  catch (cause) {
    if (signal.aborted) throw signal.reason;
    throw new Error(`desktop: ${method}: ${cause instanceof Error ? cause.message : String(cause)}`, { cause });
  }
}
function object(value: unknown): Record<string, unknown> {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) throw new Error('desktop: expected an object');
  return value as Record<string, unknown>;
}
function text(value: unknown): string { if (typeof value !== 'string') throw new Error('desktop: expected text'); return value; }
function nullableText(value: unknown): string | null { return value === null ? null : text(value); }
function flag(value: unknown): boolean { if (typeof value !== 'boolean') throw new Error('desktop: expected boolean'); return value; }
function sequence(value: unknown): number { if (typeof value !== 'number' || !Number.isSafeInteger(value) || value < 0) throw new Error('desktop: unsafe item position'); return value; }
function list(value: unknown): readonly unknown[] { if (value === null) return []; if (!Array.isArray(value)) throw new Error('desktop: expected array'); return value; }
function identity(value: unknown): SessionIdentity { const key = object(value); return { agent: text(key.agent), nativeId: text(key.nativeId) }; }
function provider(agent: string): SessionSummary['provider'] {
  if (agent === 'codex' || agent === 'claudecode') return agent;
  return 'unknown';
}
function projectSnapshot(value: unknown): ProjectSnapshot {
  const data = object(value);
  return {
    projects: list(data.projects).map(value => { const p = object(value); return { cwd: text(p.cwd), agents: list(p.agents).map(text), selected: flag(p.selected), available: flag(p.available) }; }),
    selected: list(data.selected).map(text),
    issues: list(data.issues).map(value => { const issue = object(value); return { agent: text(issue.agent), path: text(issue.path), message: text(issue.message) }; }),
  };
}
const keyArgument = (key: SessionIdentity) => ({ agent: key.agent, nativeId: key.nativeId });
// Every call goes to the one desktop service; its wire is camelCase.
const method = (name: string) => `asx/internal/service.Desktop.${name}`;

// All parsing stays at this external boundary. service.Desktop sends only the
// fields read here; no Sources, writer, usage integer or time.Location crosses
// into the feature modules. Unsupported positions fail instead of rounding.
export function createDesktopClient(call: Invoke = invoke): DesktopClient {
  return {
    async projects(signal) { return projectSnapshot(await call(method('Projects'), [], signal)); },
    async selectProjects(paths, signal) { return projectSnapshot(await call(method('SelectProjects'), [[...paths]], signal)); },
    async sessions(cursor, signal) {
      const data = object(await call(method('Sessions'), [cursor], signal));
      return { sessions: list(data.sessions).map(value => {
        const row = object(value), session = identity(row.session);
        return { session, title: nullableText(row.title), cwd: text(row.cwd), provider: provider(session.agent) };
      }), next: text(data.next) };
    },
    async summary(key, signal) {
      const data = object(await call(method('Session'), [keyArgument(key)], signal));
      const actual = identity(data.session);
      if (actual.agent !== key.agent || actual.nativeId !== key.nativeId) throw new Error('desktop: summary belongs to another session');
      return { session: actual, title: nullableText(data.title), cwd: nullableText(data.cwd), provider: provider(actual.agent) };
    },
    async search(query, cursor, signal) {
      const data = object(await call(method('Search'), [{ text: query, cursor, limit: 50 }], signal));
      return { hits: list(data.hits).map(value => {
        const hit = object(value), field = text(hit.field);
        if (field !== 'title' && field !== 'user_input' && field !== 'assistant') throw new Error('desktop: unsupported search field');
        return { target: searchTarget(identity(hit.session), hit.turnSeq === null ? null : sequence(hit.turnSeq), hit.itemSeq === null ? null : sequence(hit.itemSeq)), text: text(hit.snippet), field };
      }), next: text(data.next) };
    },
    async loadPage(request, signal) {
      const data = object(await call(method('Items'), [{ session: keyArgument(request.session), fromTurn: request.fromTurn, kinds: [request.kind], limit: 100, cursor: request.cursor }], signal));
      return {
        items: list(data.items).map(value => {
          const item = object(value), kind = text(item.kind);
          if (!itemKinds.includes(kind as ItemKind)) throw new Error('desktop: unknown item kind');
          return { session: identity(item.session), turnSeq: sequence(item.turnSeq), seq: sequence(item.seq), kind: kind as ItemKind, text: nullableText(item.text) };
        }),
        toolCalls: list(data.toolCalls).map(value => {
          const tool = object(value);
          return { session: identity(tool.session), turnSeq: sequence(tool.turnSeq), itemSeq: sequence(tool.itemSeq), name: text(tool.name), argSummary: nullableText(tool.argSummary), resultItemSeq: tool.resultItemSeq === null ? null : sequence(tool.resultItemSeq), ok: tool.ok === null ? null : flag(tool.ok) };
        }),
        next: text(data.next),
      };
    },
  };
}
