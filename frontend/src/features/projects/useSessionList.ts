import { useEffect, useMemo, useState } from 'react';
import { SessionList, type SessionListState, type SessionLoader } from './session-list.ts';

export function useSessionList(load: SessionLoader, project: string, pollMs: number) {
  const [state, setState] = useState<SessionListState>({ phase: 'loading', sessions: [], next: '' });
  const list = useMemo(() => new SessionList(load, project, setState), [load, project]);
  useEffect(() => {
    list.start();
    const refresh = () => { if (!document.hidden) list.refreshFirstPage(); };
    const timer = setInterval(refresh, pollMs);
    window.addEventListener('focus', refresh);
    return () => { clearInterval(timer); window.removeEventListener('focus', refresh); list.stop(); };
  }, [list, pollMs]);
  return { state, loadMore: () => list.loadMore(), reset: () => list.reset(), retry: () => list.retry() };
}
