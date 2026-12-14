import { useLayoutEffect, useState } from 'react';

export const themes = ['system', 'light', 'dark'] as const;
export type Theme = typeof themes[number];
export type PreferenceStorage = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>;
const themeKey = 'asx.theme';

export function isTheme(value: unknown): value is Theme {
  return themes.includes(value as Theme);
}
export function readTheme(storage: PreferenceStorage): Theme {
  const stored = storage.getItem(themeKey);
  if (stored === null) return 'system';
  if (isTheme(stored)) return stored;
  storage.removeItem(themeKey);
  return 'system';
}
export function applyTheme(root: Pick<HTMLElement, 'style' | 'dataset'>, theme: Theme): void {
  root.style.colorScheme = theme === 'system' ? 'light dark' : theme;
  root.dataset.theme = theme;
}
export function useTheme(storage: PreferenceStorage): [Theme, (theme: Theme) => void] {
  const [theme, setTheme] = useState(() => readTheme(storage));
  useLayoutEffect(() => applyTheme(document.documentElement, theme), [theme]);
  return [theme, next => { storage.setItem(themeKey, next); setTheme(next); }];
}
