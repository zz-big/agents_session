import { useEffect, useRef, useState } from 'react';
import type { HistoryLocation } from '../domain/history.ts';
import type { SessionIdentity, SessionSummary } from '../domain/session.ts';

export type Selection = Readonly<{ summary: SessionSummary; position: HistoryLocation['position'] }>;

export function useNavigation(loadSummary: (key: SessionIdentity, signal: AbortSignal) => Promise<SessionSummary>, report: (cause: unknown) => void) {
  const [selection, setSelection] = useState<Selection | null>(null);
  const [searchOpen, setSearchOpen] = useState(false), [settingsOpen, setSettingsOpen] = useState(false);
  const [listOpen, setListOpen] = useState(true), [mobileDetail, setMobileDetail] = useState(false);
  const opening = useRef(new AbortController());
  useEffect(() => () => opening.current.abort(), []);
  return {
    selection, searchOpen, settingsOpen, listOpen, mobileDetail,
    openSearch() { setSearchOpen(true); },
    closeSearch() { setSearchOpen(false); },
    openSettings() { setSettingsOpen(true); },
    closeSettings() { setSettingsOpen(false); },
    select(summary: SessionSummary) { opening.current.abort(); setSelection({ summary, position: null }); setSettingsOpen(false); setMobileDetail(true); },
    async openHit(target: HistoryLocation) {
      opening.current.abort(); opening.current = new AbortController();
      const signal = opening.current.signal;
      setSearchOpen(false);
      try {
        const summary = await loadSummary(target.session, signal);
        if (!signal.aborted) { setSelection({ summary, position: target.position }); setSettingsOpen(false); setMobileDetail(true); }
      } catch (cause) { if (!signal.aborted) report(cause); }
    },
    leaveProject(path: string) { if (selection?.summary.project === path) setSelection(null); },
    back() { setMobileDetail(false); },
    toggleSidebar(open: boolean) { setListOpen(open); if (open) setMobileDetail(false); },
  };
}
