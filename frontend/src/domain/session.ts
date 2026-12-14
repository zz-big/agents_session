export type SessionIdentity = Readonly<{ agent: string; nativeId: string }>;
export type SessionSummary = Readonly<{
  session: SessionIdentity;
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
export function sessionKey(session: SessionIdentity): string {
  return JSON.stringify([session.agent, session.nativeId]);
}
export function sessionRef(session: SessionIdentity): string {
  return `${session.agent}/${session.nativeId}`;
}
