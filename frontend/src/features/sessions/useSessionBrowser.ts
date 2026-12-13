import { useCallback, useEffect, useRef, useState } from 'react';
import { sessionIdentity, type SessionSummary } from './browser.ts';

type Page = Readonly<{ sessions: readonly SessionSummary[]; next: string }>;
export type SessionLoader = (cursor: string, signal: AbortSignal) => Promise<Page>;
export type BrowserState =
  | { phase: 'loading'; sessions: readonly SessionSummary[]; next: string }
  | { phase: 'ready'; sessions: readonly SessionSummary[]; next: string }
  | { phase: 'failed'; sessions: readonly SessionSummary[]; next: string; error: Error };

// The backend catalog owns project folders. This reader owns only the bounded
// global session page and its opaque cursor; it never scans the whole database.
export function useSessionBrowser(load: SessionLoader, selectedProjects: readonly string[]) {
  const [state, setState] = useState<BrowserState>({ phase: 'loading', sessions: [], next: '' });
  const current = useRef(new AbortController()), generation = useRef(0), pending = useRef(false);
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
      const page = await load(cursor, signal);
      if (signal.aborted || epoch !== generation.current) return;
      if (page.next && page.next === cursor) throw new Error('sessions: repeated cursor');
      const rows = new Map((more ? before.sessions : []).map(row => [sessionIdentity(row.session), row]));
      for (const row of page.sessions) rows.set(sessionIdentity(row.session), row);
      setState({ phase: 'ready', sessions: [...rows.values()], next: page.next });
    } catch (cause) {
      if (!signal.aborted && epoch === generation.current) setState({ phase: 'failed', sessions: before.sessions, next: cursor, error: cause instanceof Error ? cause : new Error(String(cause)) });
    } finally { if (epoch === generation.current) pending.current = false; }
  }, [load]);
  const scope = JSON.stringify(selectedProjects);
  useEffect(() => {
    if (selectedProjects.length === 0) {
      current.current.abort(); generation.current++; pending.current = false;
      setState({ phase: 'ready', sessions: [], next: '' });
      return;
    }
    void request(false);
    // Until the first committed session appears, refresh a single bounded page.
    // Once data is visible, refresh is explicit so selection is not reordered.
    const timer = setInterval(() => {
      if (!document.hidden && !pending.current && latest.current.phase === 'ready' && latest.current.sessions.length === 0 && selectedProjects.length > 0) void request(false);
    }, 2000);
    return () => { clearInterval(timer); current.current.abort(); generation.current++; pending.current = false; };
  }, [request, scope]);
  return { state, refresh: () => { void request(false); }, loadMore: () => { void request(true); }, retry: () => { void request(latest.current.next !== ''); } };
}
