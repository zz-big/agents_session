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
function identity(value: unknown): SessionIdentity { const key = object(value); return { agent: text(key.Agent), nativeId: text(key.NativeID) }; }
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
const keyArgument = (key: SessionIdentity) => ({ Agent: key.agent, NativeID: key.nativeId });

// All parsing stays at this external boundary. Existing service read semantics
// remain unchanged; no Sources, writer, usage integer or time.Location crosses
// into the feature modules. Unsupported positions fail instead of rounding.
export function createDesktopClient(call: Invoke = invoke): DesktopClient {
  return {
    async projects(signal) { return projectSnapshot(await call('asx/internal/app.ProjectService.List', [], signal)); },
    async selectProjects(paths, signal) { return projectSnapshot(await call('asx/internal/app.ProjectService.Select', [[...paths]], signal)); },
    async sessions(cursor, signal) {
      const data = object(await call('asx/internal/app.ProjectService.Sessions', [cursor], signal));
      return { sessions: list(data.sessions).map(value => {
        const row = object(value), agent = text(row.agent);
        return { session: { agent, nativeId: text(row.nativeId) }, title: nullableText(row.title), cwd: text(row.cwd), provider: provider(agent) };
      }), next: text(data.next) };
    },
    async summary(key, signal) {
      const data = object(await call('asx/internal/service.Sessions.Get', [keyArgument(key)], signal)), session = object(data.Session);
      const actual = identity(session.Key);
      if (actual.agent !== key.agent || actual.nativeId !== key.nativeId) throw new Error('desktop: summary belongs to another session');
      return { session: actual, title: nullableText(data.Title), cwd: nullableText(session.Cwd), provider: provider(actual.agent) };
    },
    async search(query, cursor, signal) {
      const data = object(await call('asx/internal/service.Sessions.Search', [{ Text: query, Cursor: cursor, Limit: 50 }], signal));
      return { hits: list(data.Hits).map(value => {
        const hit = object(value), field = text(hit.Field);
        if (field !== 'title' && field !== 'user_input' && field !== 'assistant') throw new Error('desktop: unsupported search field');
        return { target: searchTarget(identity(hit.Session), hit.TurnSeq === null ? null : sequence(hit.TurnSeq), hit.ItemSeq === null ? null : sequence(hit.ItemSeq)), text: text(hit.Snippet), field };
      }), next: text(data.Next) };
    },
    async loadPage(request, signal) {
      const data = object(await call('asx/internal/service.Sessions.Items', [{ Session: keyArgument(request.session), FromTurn: request.fromTurn, Kinds: [request.kind], Limit: 100, Cursor: request.cursor }], signal));
      return {
        items: list(data.Items).map(value => {
          const item = object(value), kind = text(item.Kind);
          if (!itemKinds.includes(kind as ItemKind)) throw new Error('desktop: unknown item kind');
          return { session: identity(item.Session), turnSeq: sequence(item.TurnSeq), seq: sequence(item.Seq), kind: kind as ItemKind, text: nullableText(item.Text) };
        }),
        toolCalls: list(data.ToolCalls).map(value => {
          const tool = object(value);
          return { session: identity(tool.Session), turnSeq: sequence(tool.TurnSeq), itemSeq: sequence(tool.ItemSeq), name: text(tool.Name), argSummary: nullableText(tool.ArgSummary), resultItemSeq: tool.ResultItemSeq === null ? null : sequence(tool.ResultItemSeq), ok: tool.OK === null ? null : flag(tool.OK) };
        }),
        next: text(data.Next),
      };
    },
  };
}
