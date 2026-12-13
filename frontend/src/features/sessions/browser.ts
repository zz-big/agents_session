import type { SessionIdentity } from './history.ts';

export type Provider = 'codex' | 'claudecode' | 'unknown';
export type SessionSummary = Readonly<{
  session: SessionIdentity;
  provider: Provider;
  title: string | null;
  cwd: string | null;
  project: string;
  branch: string | null;
  startedAt: string | null;
  lastActiveAt: string | null;
  turns: number;
}>;
export type SessionDetail = SessionSummary & Readonly<{
  agentVersion: string | null;
  models: readonly string[];
  inputTokens: number;
  outputTokens: number;
  cacheRead: number;
}>;
export type SessionPage = Readonly<{ sessions: readonly SessionSummary[]; next: string }>;
export function sessionIdentity(session: SessionIdentity): string {
  return JSON.stringify([session.agent, session.nativeId]);
}
export function sessionRef(session: SessionIdentity): string {
  return `${session.agent}/${session.nativeId}`;
}
