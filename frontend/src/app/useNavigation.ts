import { useState } from 'react';
import type { HistoryLocation } from '../domain/history.ts';
import type { SessionIdentity, SessionSummary } from '../domain/session.ts';
import { useLatestSignal } from '../lib/async.ts';

export type Selection = Readonly<{ summary: SessionSummary; position: HistoryLocation['position'] }>;

export function useNavigation(loadSummary: (key: SessionIdentity, signal: AbortSignal) => Promise<SessionSummary>, report: (cause: unknown) => void, settingsAtStart = false) {
  const [selection, setSelection] = useState<Selection | null>(null);
  const [searchOpen, setSearchOpen] = useState(false), [settingsOpen, setSettingsOpen] = useState(settingsAtStart);
  const [listOpen, setListOpen] = useState(true);
  const opening = useLatestSignal();
  return {
    selection, searchOpen, settingsOpen, listOpen,
    openSearch() { setSearchOpen(true); },
    closeSearch() { setSearchOpen(false); },
    openSettings() { setSettingsOpen(true); },
    closeSettings() { setSettingsOpen(false); },
    select(summary: SessionSummary) { opening.cancel(); setSelection({ summary, position: null }); setSettingsOpen(false); },
    async openHit(target: HistoryLocation) {
      const signal = opening.next();
      setSearchOpen(false);
      try {
        const summary = await loadSummary(target.session, signal);
        if (!signal.aborted) { setSelection({ summary, position: target.position }); setSettingsOpen(false); }
      } catch (cause) { if (!signal.aborted) report(cause); }
    },
    leaveMachine() { opening.cancel(); setSelection(null); setSearchOpen(false); },
    leaveProject(path: string) { if (selection?.summary.project === path) setSelection(null); },
    toggleSidebar(open: boolean) { setListOpen(open); },
  };
}
