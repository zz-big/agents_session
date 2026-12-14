import { useCallback, useEffect, useRef, useState } from 'react';
import { sessionKey, type SessionPage, type SessionSummary } from '../../domain/session.ts';
import { toError } from '../../lib/errors.ts';
import { checkNextCursor, mergeRows } from '../../lib/pager.ts';

export type SessionLoader = (project: string, cursor: string, signal: AbortSignal) => Promise<SessionPage>;
export type SessionListState =
  | { phase: 'loading'; sessions: readonly SessionSummary[]; next: string }
  | { phase: 'ready'; sessions: readonly SessionSummary[]; next: string }
  | { phase: 'failed'; sessions: readonly SessionSummary[]; next: string; error: Error };

export function useSessionList(load: SessionLoader, project: string, pollMs: number) {
  const [state, setState] = useState<SessionListState>({ phase: 'loading', sessions: [], next: '' });
  const current = useRef(new AbortController()), generation = useRef(0), pending = useRef(false), extended = useRef(false);
  const latest = useRef(state); latest.current = state;
  const request = useCallback(async (more: boolean) => {
    if (more && pending.current) return;
    if (!more) { current.current.abort(); current.current = new AbortController(); generation.current++; }
    const epoch = generation.current, signal = current.current.signal, before = latest.current;
    const cursor = more ? before.next : '';
    if (more && !cursor) return;
    pending.current = true;
    setState({ phase: 'loading', sessions: before.sessions, next: cursor });
    try {
      const page = await load(project, cursor, signal);
      if (signal.aborted || epoch !== generation.current) return;
      checkNextCursor('sessions', cursor, page.next);
      const sessions = mergeRows(more ? before.sessions : [], page.sessions, row => sessionKey(row.session));
      extended.current = more;
      setState({ phase: 'ready', sessions, next: page.next });
    } catch (cause) {
      if (!signal.aborted && epoch === generation.current) setState({ phase: 'failed', sessions: before.sessions, next: cursor, error: toError(cause) });
    } finally { if (epoch === generation.current) pending.current = false; }
  }, [load, project]);
  useEffect(() => {
    void request(false);
    const refreshFirstPage = () => {
      const now = latest.current;
      if (!document.hidden && !pending.current && !extended.current && now.phase === 'ready') void request(false);
    };
    const timer = setInterval(refreshFirstPage, pollMs);
    window.addEventListener('focus', refreshFirstPage);
    return () => { clearInterval(timer); window.removeEventListener('focus', refreshFirstPage); current.current.abort(); generation.current++; pending.current = false; };
  }, [request, pollMs]);
  return { state, loadMore: () => { void request(true); }, retry: () => { void request(latest.current.next !== ''); } };
}
