import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { createHistory, type History, type HistorySnapshot, type ItemKind, type PageLoader, type SessionIdentity } from './history.ts';

import { conversationKinds, processKinds, projectReading } from './timeline.ts';

// React only observes immutable snapshots. This adapter owns request startup,
// cancellation and the visible read policy; components never sequence pages.
export function useHistory(session: SessionIdentity, loadPage: PageLoader, fromTurn: number, showProcess: boolean) {
  const current = useRef<History | null>(null);
  const [snapshot, setSnapshot] = useState<HistorySnapshot | null>(null);
  const publish = useCallback((history: History) => {
    if (current.current === history) setSnapshot(history.getSnapshot());
  }, []);
  const loadKind = useCallback((kind: ItemKind) => {
    const history = current.current;
    if (!history) return;
    const request = history.loadMore(kind);
    publish(history);
    // The rejection becomes the reader's visible error state. It must not
    // escape as an unhandled promise from a React event handler.
    void request.then(() => publish(history), () => publish(history));
  }, [publish]);
  useEffect(() => {
    const history = createHistory({ agent: session.agent, nativeId: session.nativeId }, loadPage);
    current.current = history;
    history.refresh(fromTurn);
    for (const kind of conversationKinds) loadKind(kind);
    return () => { current.current = null; history.dispose(); };
  }, [session.agent, session.nativeId, loadPage, fromTurn, loadKind]);
  useEffect(() => {
    if (showProcess) for (const kind of processKinds) loadKind(kind);
  }, [showProcess, session.agent, session.nativeId, fromTurn, loadKind]);

  const active = snapshot?.status === 'active' ? snapshot : null;
  const projection = useMemo(() => projectReading(active, showProcess), [active, showProcess]);
  function loadVisible(status: 'ready' | 'error') {
    const history = current.current?.getSnapshot();
    if (history?.status !== 'active') return;
    for (const kind of [...conversationKinds, ...processKinds]) {
      if (history.streams[kind].status === status && (status === 'error' || showProcess || kind !== 'reasoning')) loadKind(kind);
    }
  }
  const loadResults = useCallback(() => loadKind('tool_result'), [loadKind]);
  return {
    ...projection,
    loadMore: () => loadVisible('ready'),
    retry: () => loadVisible('error'),
    loadResults,
    refresh() {
      const history = current.current;
      if (!history) return;
      history.refresh(fromTurn);
      for (const kind of showProcess ? [...conversationKinds, ...processKinds] : conversationKinds) loadKind(kind);
    },
  };
}
