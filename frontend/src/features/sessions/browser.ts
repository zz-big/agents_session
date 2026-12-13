import type { SessionIdentity } from './history.ts';

export type SessionSummary = Readonly<{
  session: SessionIdentity;
  title: string | null;
  cwd: string | null;
  provider: 'codex' | 'claudecode' | 'unknown';
}>;
export type ProjectGroup = Readonly<{
  cwd: string | null;
  sessions: readonly SessionSummary[];
}>;
export function sessionIdentity(session: SessionIdentity): string {
  return JSON.stringify([session.agent, session.nativeId]);
}
// Groups only a caller's already-complete collection (currently the fake
// boundary). It is not an index over a partially loaded backend session list.
export function groupSessions(sessions: readonly SessionSummary[]): readonly ProjectGroup[] {
  const groups = new Map<string | null, SessionSummary[]>();
  for (const session of sessions) {
    const children = groups.get(session.cwd) ?? [];
    children.push(session); groups.set(session.cwd, children);
  }
  return Object.freeze([...groups].map(([cwd, children]) => Object.freeze({ cwd, sessions: Object.freeze(children) })));
}
