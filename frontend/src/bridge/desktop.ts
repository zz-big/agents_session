import type { AgentName } from '../domain/agent.ts';
import { attachmentKinds, historyLocation, itemKinds, type AttachmentContent, type AttachmentKey, type AttachmentKind, type HistoryPage, type ItemKind, type OutlineTurn, type PageRequest } from '../domain/history.ts';
import { isIntegrationState, type IntegrationState, type Integrations } from '../domain/integration.ts';
import type { ProjectSelection } from '../domain/project.ts';
import type { SearchPage } from '../domain/search.ts';
import type { SessionDetail, SessionIdentity, SessionPage, SessionSummary } from '../domain/session.ts';
import { toError } from '../lib/errors.ts';

export interface DesktopClient {
  projects(signal: AbortSignal): Promise<ProjectSelection>;
  selectProjects(paths: readonly string[], signal: AbortSignal): Promise<ProjectSelection>;
  chooseFolder(signal: AbortSignal): Promise<string | null>;
  agents(signal: AbortSignal): Promise<readonly AgentName[]>;
  sessions(project: string, cursor: string, signal: AbortSignal): Promise<SessionPage>;
  summary(key: SessionIdentity, signal: AbortSignal): Promise<SessionDetail>;
  search(text: string, cursor: string, signal: AbortSignal): Promise<SearchPage>;
  loadPage(request: PageRequest, signal: AbortSignal): Promise<HistoryPage>;
  outline(key: SessionIdentity, signal: AbortSignal): Promise<readonly OutlineTurn[]>;
  attachment(key: AttachmentKey, signal: AbortSignal): Promise<AttachmentContent>;
  saveAttachment(key: AttachmentKey, signal: AbortSignal): Promise<boolean>;
  revealAttachment(key: AttachmentKey, signal: AbortSignal): Promise<void>;
  openAttachment(key: AttachmentKey, signal: AbortSignal): Promise<void>;
  integrations(signal: AbortSignal): Promise<Integrations>;
  installSkill(agent: string, signal: AbortSignal): Promise<Integrations>;
  removeSkill(agent: string, signal: AbortSignal): Promise<Integrations>;
}
export type Invoke = (method: string, args: readonly unknown[], signal: AbortSignal) => Promise<unknown>;
type NativeCall = Promise<unknown> & { cancelOn(signal: AbortSignal): NativeCall };
type Runtime = { Call: { ByName(method: string, ...args: readonly unknown[]): NativeCall } };
let runtime: Promise<Runtime> | undefined;
async function invoke(method: string, args: readonly unknown[], signal: AbortSignal): Promise<unknown> {
  signal.throwIfAborted();
  const path = '/wails/runtime.js';
  runtime ??= import(/* @vite-ignore */ path) as Promise<Runtime>;
  let api: Runtime;
  try { api = await runtime; }
  catch (cause) { runtime = undefined; throw new Error('desktop: native runtime could not load', { cause }); }
  signal.throwIfAborted();
  try { return await api.Call.ByName(method, ...args).cancelOn(signal); }
  catch (cause) {
    if (signal.aborted) throw signal.reason;
    throw new Error(`desktop: ${method}: ${toError(cause).message}`, { cause });
  }
}
function object(value: unknown): Record<string, unknown> {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) throw new Error('desktop: expected an object');
  return value as Record<string, unknown>;
}
function text(value: unknown): string { if (typeof value !== 'string') throw new Error('desktop: expected text'); return value; }
function nullableText(value: unknown): string | null { return value === null || value === undefined ? null : text(value); }
function flag(value: unknown): boolean { if (typeof value !== 'boolean') throw new Error('desktop: expected boolean'); return value; }
function count(value: unknown): number { if (typeof value !== 'number' || !Number.isSafeInteger(value) || value < 0) throw new Error('desktop: expected a count'); return value; }
function sequence(value: unknown): number { if (typeof value !== 'number' || !Number.isSafeInteger(value) || value < 0) throw new Error('desktop: unsafe item position'); return value; }
function list(value: unknown): readonly unknown[] { if (value === null) return []; if (!Array.isArray(value)) throw new Error('desktop: expected array'); return value; }
function identity(value: unknown): SessionIdentity { const key = object(value); return { agent: text(key.agent), nativeId: text(key.nativeId) }; }
function summaryOf(value: unknown): SessionSummary {
  const row = object(value), session = identity(row.session);
  return {
    session, title: nullableText(row.title), cwd: nullableText(row.cwd), project: text(row.project),
    branch: nullableText(row.branch), startedAt: nullableText(row.startedAt), lastActiveAt: nullableText(row.lastActiveAt), turns: count(row.turns),
  };
}
function projectSelection(value: unknown): ProjectSelection {
  return { selected: list(object(value).selected).map(text) };
}
function state(value: unknown): IntegrationState {
  if (!isIntegrationState(value)) throw new Error('desktop: unknown integration state');
  return value;
}
function integrationsOf(value: unknown): Integrations {
  const data = object(value), command = object(data.command);
  return {
    command: { state: state(command.state), path: text(command.path) },
    skills: list(data.skills).map(entry => { const skill = object(entry); return { agent: text(skill.agent), displayName: text(skill.displayName), state: state(skill.state), path: text(skill.path) }; }),
  };
}
const keyArgument = (key: SessionIdentity) => ({ agent: key.agent, nativeId: key.nativeId });
const attachmentArgument = (key: AttachmentKey) => ({ session: keyArgument(key.session), turnSeq: key.turnSeq, itemSeq: key.itemSeq, index: key.index });
function bytesOf(value: unknown): Uint8Array {
  const encoded = text(value), binary = atob(encoded), out = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) out[i] = binary.charCodeAt(i);
  return out;
}
const method = (name: string) => `asx/internal/service.Desktop.${name}`;

export function itemRequest(request: PageRequest) {
  const base = { session: keyArgument(request.session), kinds: [request.kind], limit: 100, cursor: request.cursor };
  if (request.direction === 'newer') return { ...base, fromTurn: request.anchor ?? 0, beforeTurn: null, backward: false };
  return { ...base, fromTurn: 0, beforeTurn: request.anchor, backward: true };
}

export function createDesktopClient(call: Invoke = invoke): DesktopClient {
  return {
    async agents(signal) {
      return list(await call(method('Agents'), [], signal)).map(value => { const a = object(value); return { agent: text(a.agent), displayName: text(a.displayName) }; });
    },
    async integrations(signal) { return integrationsOf(await call(method('Integrations'), [], signal)); },
    async installSkill(agent, signal) { return integrationsOf(await call(method('InstallSkill'), [agent], signal)); },
    async removeSkill(agent, signal) { return integrationsOf(await call(method('RemoveSkill'), [agent], signal)); },
    async projects(signal) { return projectSelection(await call(method('Projects'), [], signal)); },
    async selectProjects(paths, signal) { return projectSelection(await call(method('SelectProjects'), [[...paths]], signal)); },
    async chooseFolder(signal) { const path = text(await call('main.Folders.Choose', [], signal)); return path === '' ? null : path; },
    async sessions(project, cursor, signal) {
      const data = object(await call(method('Sessions'), [{ project, cursor }], signal));
      return { sessions: list(data.sessions).map(summaryOf), next: text(data.next) };
    },
    async summary(key, signal) {
      const data = object(await call(method('Session'), [keyArgument(key)], signal));
      const summary = summaryOf(data);
      if (summary.session.agent !== key.agent || summary.session.nativeId !== key.nativeId) throw new Error('desktop: summary belongs to another session');
      return { ...summary, agentVersion: nullableText(data.agentVersion), models: list(data.models).map(text), inputTokens: count(data.inputTokens), outputTokens: count(data.outputTokens), cacheRead: count(data.cacheRead) };
    },
    async search(query, cursor, signal) {
      const data = object(await call(method('Search'), [{ text: query, cursor, limit: 50 }], signal));
      return { hits: list(data.hits).map(value => {
        const hit = object(value), field = text(hit.field);
        if (field !== 'title' && field !== 'user_input' && field !== 'assistant') throw new Error('desktop: unsupported search field');
        return {
          target: historyLocation(identity(hit.session), hit.turnSeq === null ? null : sequence(hit.turnSeq), hit.itemSeq === null ? null : sequence(hit.itemSeq)),
          title: nullableText(hit.title), project: text(hit.project), at: nullableText(hit.at), text: text(hit.snippet), field,
        };
      }), next: text(data.next) };
    },
    async loadPage(request, signal) {
      const data = object(await call(method('Items'), [itemRequest(request)], signal));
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
        attachments: list(data.attachments).map(value => {
          const ref = object(value), kind = text(ref.kind);
          if (!attachmentKinds.includes(kind as AttachmentKind)) throw new Error('desktop: unknown attachment kind');
          return { session: identity(ref.session), turnSeq: sequence(ref.turnSeq), itemSeq: sequence(ref.itemSeq), index: sequence(ref.index), kind: kind as AttachmentKind, name: nullableText(ref.name), mediaType: text(ref.mediaType), bytes: count(ref.bytes), stored: flag(ref.stored), path: nullableText(ref.path), openable: flag(ref.openable) };
        }),
        next: text(data.next),
      };
    },
    async outline(key, signal) {
      return list(await call(method('Outline'), [keyArgument(key)], signal)).map(value => { const turn = object(value); return { seq: sequence(turn.turnSeq), prompt: text(turn.prompt) }; });
    },
    async attachment(key, signal) {
      const data = object(await call(method('Attachment'), [attachmentArgument(key)], signal));
      return { fileName: text(data.fileName), mediaType: text(data.mediaType), data: bytesOf(data.data) };
    },
    async saveAttachment(key, signal) { return flag(await call('main.Files.SaveAttachment', [attachmentArgument(key)], signal)); },
    async revealAttachment(key, signal) { await call('main.Files.RevealAttachment', [attachmentArgument(key)], signal); },
    async openAttachment(key, signal) { await call('main.Files.OpenAttachment', [attachmentArgument(key)], signal); },
  };
}
