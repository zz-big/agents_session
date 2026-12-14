import { useLayoutEffect, useState } from 'react';
import { isLanguage, languageKey, type Language } from '../lib/i18n.ts';

export const themes = ['system', 'light', 'dark'] as const;
export type Theme = typeof themes[number];
export type PreferenceStorage = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>;
const themeKey = 'asx.theme';
const reopenSettingsKey = 'asx.reopenSettings';

function isTheme(value: unknown): value is Theme {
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
export function readLanguage(storage: PreferenceStorage): Language {
  const stored = storage.getItem(languageKey);
  if (stored === null) return 'system';
  if (isLanguage(stored)) return stored;
  storage.removeItem(languageKey);
  return 'system';
}
export function changeLanguage(storage: PreferenceStorage, language: Language, reload: () => void): void {
  if (readLanguage(storage) === language) return;
  storage.setItem(languageKey, language);
  storage.setItem(reopenSettingsKey, 'general');
  reload();
}
export function takeReopenSettings(storage: PreferenceStorage): boolean {
  const reopen = storage.getItem(reopenSettingsKey) !== null;
  storage.removeItem(reopenSettingsKey);
  return reopen;
}
