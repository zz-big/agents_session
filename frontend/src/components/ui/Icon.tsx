export type IconName = 'search' | 'refresh' | 'close' | 'menu' | 'theme' | 'panel' | 'folder' | 'chevron' | 'plus' | 'settings' | 'home';
const paths: Record<IconName, string> = {
  home: 'M3 10l9-7 9 7v11h-6v-7H9v7H3z',
  search: 'M21 21l-5-5M18 10a8 8 0 1 1-16 0 8 8 0 0 1 16 0',
  refresh: 'M20 7v5h-5M4 17v-5h5M20 12a8 8 0 0 0-14-5M4 12a8 8 0 0 0 14 5',
  close: 'M6 6l12 12M6 18L18 6',
  menu: 'M5 6h14M5 12h14M5 18h14',
  theme: 'M20 14a8 8 0 0 1-10-10 8 8 0 1 0 10 10',
  panel: 'M4 4h16v16H4zM9 4v16',
  folder: 'M3 7V5h6l2 2h10v13H3z',
  chevron: 'M6 9l6 6 6-6',
  plus: 'M12 5v14M5 12h14',
  settings: 'M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8M12 2v3M12 19v3M2 12h3M19 12h3M5 5l2 2M17 17l2 2M5 19l2-2M17 7l2-2',
};
export function Icon({ name }: { name: IconName }) {
  return <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d={paths[name]} /></svg>;
}
