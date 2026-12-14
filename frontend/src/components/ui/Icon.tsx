export type IconName = 'search' | 'refresh' | 'close' | 'info' | 'panel' | 'terminal' | 'folder' | 'folderPlus' | 'chevron' | 'back' | 'settings' | 'copy' | 'check' | 'remove' | 'file' | 'download' | 'devices' | 'laptop';
const paths: Record<IconName, string> = {
  search: 'M21 21l-5-5M18 10a8 8 0 1 1-16 0 8 8 0 0 1 16 0',
  refresh: 'M20 7v5h-5M4 17v-5h5M20 12a8 8 0 0 0-14-5M4 12a8 8 0 0 0 14 5',
  close: 'M6 6l12 12M6 18L18 6',
  info: 'M12 22a10 10 0 1 0 0-20 10 10 0 0 0 0 20M12 16v-5M12 8h.01',
  panel: 'M4 4h16v16H4zM9 4v16',
  terminal: 'M3 5h18v14H3zM7 9l3 3-3 3M12 15h5',
  folder: 'M3 7V5h6l2 2h10v13H3z',
  folderPlus: 'M3 7V5h6l2 2h10v13H3zM12 11v6M9 14h6',
  chevron: 'M6 9l6 6 6-6',
  back: 'M15 6l-6 6 6 6',
  settings: 'M10.07 5.27L10.51 2.62L13.49 2.62L13.93 5.27A7 7 0 0 1 15.39 5.88L17.58 4.31L19.69 6.42L18.12 8.61A7 7 0 0 1 18.73 10.07L21.38 10.51L21.38 13.49L18.73 13.93A7 7 0 0 1 18.12 15.39L19.69 17.58L17.58 19.69L15.39 18.12A7 7 0 0 1 13.93 18.73L13.49 21.38L10.51 21.38L10.07 18.73A7 7 0 0 1 8.61 18.12L6.42 19.69L4.31 17.58L5.88 15.39A7 7 0 0 1 5.27 13.93L2.62 13.49L2.62 10.51L5.27 10.07A7 7 0 0 1 5.88 8.61L4.31 6.42L6.42 4.31L8.61 5.88A7 7 0 0 1 10.07 5.27ZM12 9a3 3 0 1 0 0 6 3 3 0 0 0 0-6',
  copy: 'M9 9h11v11H9zM5 15H4V4h11v1',
  check: 'M5 12l5 5L20 7',
  remove: 'M5 12h14',
  file: 'M6 3h8l4 4v14H6zM14 3v4h4',
  download: 'M12 4v11M7 10l5 5 5-5M5 20h14',
  devices: 'M3 5h13v10H3zM7 19h5M9.5 15v4M18 9h3v10h-3z',
  laptop: 'M5 6h14v10H5zM3 19h18',
};
export function Icon({ name }: { name: IconName }) {
  return <svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true"><path d={paths[name]} /></svg>;
}
