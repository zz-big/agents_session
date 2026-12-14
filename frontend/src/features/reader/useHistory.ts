import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { directions, type Direction, type ItemKind } from '../../domain/history.ts';
import type { SessionIdentity } from '../../domain/session.ts';
import { createHistory, type History, type HistorySnapshot, type PageLoader } from './model/history.ts';

import { conversationKinds, processKinds, projectReading } from './model/timeline.ts';

export function useHistory(session: SessionIdentity, loadPage: PageLoader, anchor: number | null, showProcess: boolean) {
  const current = useRef<History | null>(null);
  const [snapshot, setSnapshot] = useState<HistorySnapshot | null>(null);
  const first: Direction = anchor === null ? 'older' : 'newer';
  const publish = useCallback((history: History) => {
    if (current.current === history) setSnapshot(history.getSnapshot());
  }, []);
  const loadKind = useCallback((kind: ItemKind, direction: Direction) => {
    const history = current.current;
    if (!history) return;
    const request = history.loadMore(kind, direction);
    publish(history);
    void request.then(() => publish(history), () => publish(history));
  }, [publish]);
  useEffect(() => {
    const history = createHistory({ agent: session.agent, nativeId: session.nativeId }, loadPage);
    current.current = history;
    history.refresh(anchor);
    for (const kind of conversationKinds) loadKind(kind, first);
    return () => { current.current = null; history.dispose(); };
  }, [session.agent, session.nativeId, loadPage, anchor, first, loadKind]);
  useEffect(() => {
    if (showProcess) for (const kind of processKinds) loadKind(kind, first);
  }, [showProcess, session.agent, session.nativeId, anchor, first, loadKind]);

  const active = snapshot?.status === 'active' ? snapshot : null;
  const projection = useMemo(() => projectReading(active, showProcess), [active, showProcess]);
  const loadResults = useCallback(() => loadKind('tool_result', first), [loadKind, first]);
  return {
    ...projection,
    anchor: active ? active.anchor : undefined,
    loadOlder: () => { for (const kind of projection.older) loadKind(kind, 'older'); },
    loadNewer: () => { for (const kind of projection.newer) loadKind(kind, 'newer'); },
    retry: () => {
      const history = current.current?.getSnapshot();
      if (history?.status !== 'active') return;
      for (const direction of directions) {
        for (const kind of [...conversationKinds, ...processKinds]) if (history[direction][kind].status === 'error') loadKind(kind, direction);
      }
    },
    loadResults,
    refresh() {
      const history = current.current;
      if (!history) return;
      history.refresh(anchor);
      for (const kind of showProcess ? [...conversationKinds, ...processKinds] : conversationKinds) loadKind(kind, first);
    },
  };
}
