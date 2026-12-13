export type IconName = 'search' | 'refresh' | 'close' | 'info' | 'panel' | 'folder' | 'folderPlus' | 'chevron' | 'settings' | 'copy' | 'check' | 'remove' | 'file' | 'download';
const paths: Record<IconName, string> = {
  search: 'M21 21l-5-5M18 10a8 8 0 1 1-16 0 8 8 0 0 1 16 0',
  refresh: 'M20 7v5h-5M4 17v-5h5M20 12a8 8 0 0 0-14-5M4 12a8 8 0 0 0 14 5',
  close: 'M6 6l12 12M6 18L18 6',
  info: 'M12 22a10 10 0 1 0 0-20 10 10 0 0 0 0 20M12 16v-5M12 8h.01',
  panel: 'M4 4h16v16H4zM9 4v16',
  folder: 'M3 7V5h6l2 2h10v13H3z',
  folderPlus: 'M3 7V5h6l2 2h10v13H3zM12 11v6M9 14h6',
  chevron: 'M6 9l6 6 6-6',
  settings: 'M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8M12 2v3M12 19v3M2 12h3M19 12h3M5 5l2 2M17 17l2 2M5 19l2-2M17 7l2-2',
  copy: 'M9 9h11v11H9zM5 15H4V4h11v1',
  check: 'M5 12l5 5L20 7',
  remove: 'M5 12h14',
  file: 'M6 3h8l4 4v14H6zM14 3v4h4',
  download: 'M12 4v11M7 10l5 5 5-5M5 20h14',
};
export function Icon({ name }: { name: IconName }) {
  return <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d={paths[name]} /></svg>;
}
