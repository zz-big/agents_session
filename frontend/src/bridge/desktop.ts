import type { About } from '../domain/about.ts';
import type { AgentName } from '../domain/agent.ts';
import type { CaptureProblem } from '../domain/capture.ts';
import { attachmentKinds, historyLocation, itemKinds, type AttachmentContent, type AttachmentKey, type HistoryPage, type OutlineTurn, type PageRequest } from '../domain/history.ts';
import { integrationStates, type Integrations } from '../domain/integration.ts';
import type { ProjectSelection } from '../domain/project.ts';
import { machineProblems, remoteStates, type MachineAdd, type MachineProbe, type RemoteAccess } from '../domain/remote.ts';
import { searchFields, type SearchPage } from '../domain/search.ts';
import type { SessionDetail, SessionIdentity, SessionPage, SessionSummary } from '../domain/session.ts';
import type { UninstallRequest, UninstallResult } from '../domain/uninstall.ts';
import { toError } from '../lib/errors.ts';

export interface DesktopClient {
  on(machine: string): DesktopClient;
  machines(signal: AbortSignal): Promise<readonly string[]>;
  probeMachine(host: string, signal: AbortSignal): Promise<MachineProbe>;
  addMachine(host: string, signal: AbortSignal): Promise<MachineAdd>;
  removeMachine(host: string, signal: AbortSignal): Promise<readonly string[]>;
  discoverMachines(signal: AbortSignal): Promise<readonly string[]>;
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
  captureProblems(signal: AbortSignal): Promise<readonly CaptureProblem[]>;
  integrations(signal: AbortSignal): Promise<Integrations>;
  installSkill(agent: string, signal: AbortSignal): Promise<Integrations>;
  removeSkill(agent: string, signal: AbortSignal): Promise<Integrations>;
  remoteAccess(signal: AbortSignal): Promise<RemoteAccess>;
  setRemoteAccess(on: boolean, signal: AbortSignal): Promise<RemoteAccess>;
  forgetRemoteAccess(signal: AbortSignal): Promise<RemoteAccess>;
  openRemoteLogin(signal: AbortSignal): Promise<void>;
  uninstall(request: UninstallRequest, signal: AbortSignal): Promise<UninstallResult>;
  about(signal: AbortSignal): Promise<About>;
  openLatestRelease(signal: AbortSignal): Promise<void>;
  openRepository(signal: AbortSignal): Promise<void>;
  openIssues(signal: AbortSignal): Promise<void>;
}
type Invoke = (method: string, args: readonly unknown[], signal: AbortSignal) => Promise<unknown>;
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
function nonNegative(what: string) {
  return (value: unknown): number => { if (typeof value !== 'number' || !Number.isSafeInteger(value) || value < 0) throw new Error(`desktop: ${what}`); return value; };
}
const count = nonNegative('expected a count'), sequence = nonNegative('unsafe item position');
function oneOf<T extends string>(values: readonly T[], what: string) {
  return (value: unknown): T => { if (!values.includes(value as T)) throw new Error(`desktop: unknown ${what}`); return value as T; };
}
const state = oneOf(integrationStates, 'integration state'), searchField = oneOf(searchFields, 'search field');
const remoteState = oneOf(remoteStates, 'remote access state');
const machineProblem = oneOf(machineProblems, 'machine problem');
const itemKind = oneOf(itemKinds, 'item kind'), attachmentKind = oneOf(attachmentKinds, 'attachment kind');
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
function integrationsOf(value: unknown): Integrations {
  const data = object(value), command = object(data.command);
  return {
    command: { state: state(command.state), path: text(command.path) },
    skills: list(data.skills).map(entry => { const skill = object(entry); return { agent: text(skill.agent), displayName: text(skill.displayName), state: state(skill.state), path: text(skill.path) }; }),
  };
}
function remoteAccessOf(value: unknown): RemoteAccess {
  const r = object(value);
  return { state: remoteState(r.state), loginUrl: text(r.loginUrl), stalled: flag(r.stalled), address: text(r.address), error: text(r.error) };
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

function toolCall(value: unknown) {
  const call = object(value);
  return { name: text(call.name), argSummary: nullableText(call.argSummary), resultItemSeq: call.resultItemSeq === null ? null : sequence(call.resultItemSeq), ok: call.ok === null ? null : flag(call.ok) };
}
function attachmentRef(value: unknown) {
  const ref = object(value);
  return { session: identity(ref.session), turnSeq: sequence(ref.turnSeq), itemSeq: sequence(ref.itemSeq), index: sequence(ref.index), kind: attachmentKind(ref.kind), name: nullableText(ref.name), mediaType: text(ref.mediaType), bytes: count(ref.bytes), stored: flag(ref.stored), path: nullableText(ref.path), openable: flag(ref.openable) };
}
function machineList(value: unknown): readonly string[] { return list(object(value).machines).map(text); }
export function createDesktopClient(call: Invoke = invoke, machine = ''): DesktopClient {
  return {
    on(next) { return next === machine ? this : createDesktopClient(call, next); },
    async machines(signal) { return machineList(await call(method('Machines'), [], signal)); },
    async probeMachine(host, signal) { const probe = object(await call(method('ProbeMachine'), [host], signal)); return { online: flag(probe.online), sessions: count(probe.sessions), problem: machineProblem(probe.problem), error: text(probe.error) }; },
    async addMachine(host, signal) { const added = object(await call(method('AddMachine'), [host], signal)); return { machines: list(added.machines).map(text), problem: machineProblem(added.problem) }; },
    async removeMachine(host, signal) { return machineList(await call(method('RemoveMachine'), [host], signal)); },
    async discoverMachines(signal) { return list(await call(method('DiscoverMachines'), [], signal)).map(text); },
    async agents(signal) {
      return list(await call(method('Agents'), [], signal)).map(value => { const a = object(value); return { agent: text(a.agent), displayName: text(a.displayName) }; });
    },
    async captureProblems(signal) {
      return list(await call(method('CaptureProblems'), [], signal)).map(value => {
        const p = object(value);
        return { agent: text(p.agent), displayName: text(p.displayName), unknownKinds: count(p.unknownKinds), sourcesFailed: count(p.sourcesFailed), diagnostics: count(p.diagnostics), newerVersion: nullableText(p.newerVersion) };
      });
    },
    async integrations(signal) { return integrationsOf(await call(method('Integrations'), [], signal)); },
    async installSkill(agent, signal) { return integrationsOf(await call(method('InstallSkill'), [agent], signal)); },
    async removeSkill(agent, signal) { return integrationsOf(await call(method('RemoveSkill'), [agent], signal)); },
    async remoteAccess(signal) { return remoteAccessOf(await call(method('RemoteAccess'), [], signal)); },
    async setRemoteAccess(on, signal) { return remoteAccessOf(await call(method('SetRemoteAccess'), [on], signal)); },
    async forgetRemoteAccess(signal) { return remoteAccessOf(await call(method('ForgetRemoteAccess'), [], signal)); },
    async openRemoteLogin(signal) { await call(method('OpenRemoteLogin'), [], signal); },
    async uninstall(request, signal) { const result = object(await call(method('Uninstall'), [request], signal)); return { signOutError: text(result.signOutError), trashError: text(result.trashError) }; },
    async about(signal) { const a = object(await call(method('About'), [], signal)); return { name: text(a.name), version: text(a.version), system: text(a.system), installCommand: text(a.installCommand) }; },
    async openLatestRelease(signal) { await call(method('OpenLatestRelease'), [], signal); },
    async openRepository(signal) { await call(method('OpenRepository'), [], signal); },
    async openIssues(signal) { await call(method('OpenIssues'), [], signal); },
    async projects(signal) { return projectSelection(await call(method('Projects'), [machine], signal)); },
    async selectProjects(paths, signal) { return projectSelection(await call(method('SelectProjects'), [[...paths]], signal)); },
    async chooseFolder(signal) { const path = text(await call(method('ChooseFolder'), [], signal)); return path === '' ? null : path; },
    async sessions(project, cursor, signal) {
      const data = object(await call(method('Sessions'), [machine, { project, cursor }], signal));
      return { sessions: list(data.sessions).map(summaryOf), next: text(data.next) };
    },
    async summary(key, signal) {
      const data = object(await call(method('Session'), [machine, keyArgument(key)], signal));
      const summary = summaryOf(data);
      if (summary.session.agent !== key.agent || summary.session.nativeId !== key.nativeId) throw new Error('desktop: summary belongs to another session');
      return { ...summary, agentVersion: nullableText(data.agentVersion), models: list(data.models).map(text), inputTokens: count(data.inputTokens), outputTokens: count(data.outputTokens), cacheRead: count(data.cacheRead), readCommand: text(data.readCommand) };
    },
    async search(query, cursor, signal) {
      const data = object(await call(method('Search'), [machine, { text: query, cursor, limit: 50 }], signal));
      return { hits: list(data.hits).map(value => {
        const hit = object(value), field = searchField(hit.field);
        return {
          target: historyLocation(identity(hit.session), hit.turnSeq === null ? null : sequence(hit.turnSeq), hit.itemSeq === null ? null : sequence(hit.itemSeq)),
          title: nullableText(hit.title), project: text(hit.project), at: nullableText(hit.at), text: text(hit.snippet), field,
        };
      }), next: text(data.next) };
    },
    async loadPage(request, signal) {
      const data = object(await call(method('Items'), [machine, itemRequest(request)], signal));
      return {
        items: list(data.items).map(value => {
          const item = object(value);
          return {
            session: identity(item.session), turnSeq: sequence(item.turnSeq), seq: sequence(item.seq), kind: itemKind(item.kind), text: nullableText(item.text),
            call: item.call === null ? null : toolCall(item.call),
            attachments: list(item.attachments).map(attachmentRef),
          };
        }),
        next: text(data.next),
      };
    },
    async outline(key, signal) {
      return list(await call(method('Outline'), [machine, keyArgument(key)], signal)).map(value => { const turn = object(value); return { seq: sequence(turn.turnSeq), prompt: text(turn.prompt) }; });
    },
    async attachment(key, signal) {
      const data = object(await call(method('Attachment'), [machine, attachmentArgument(key)], signal));
      return { fileName: text(data.fileName), mediaType: text(data.mediaType), data: bytesOf(data.data) };
    },
    async saveAttachment(key, signal) { return flag(await call(method('SaveAttachment'), [machine, attachmentArgument(key)], signal)); },
    async revealAttachment(key, signal) { await call(method('RevealAttachment'), [attachmentArgument(key)], signal); },
    async openAttachment(key, signal) { await call(method('OpenAttachment'), [attachmentArgument(key)], signal); },
  };
}
