import { useLayoutEffect, useRef, useState } from 'react';
import type { PaneWidth } from '../components/ui/ResizeHandle.tsx';
import { isLanguage, languageKey, type Language } from '../lib/i18n.ts';

export const themes = ['system', 'light', 'dark'] as const;
export type Theme = typeof themes[number];
export type PreferenceStorage = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>;
const themeKey = 'asx.theme';
const reopenSettingsKey = 'asx.reopenSettings';
const machineKey = 'asx.machine';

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

export type PaneSpec = { key: string; initial: number; min: number; max: number };
export const sidebarPane: PaneSpec = { key: 'asx.sidebarWidth', initial: 268, min: 200, max: 420 };
export const infoPane: PaneSpec = { key: 'asx.infoWidth', initial: 300, min: 240, max: 520 };

export function clampWidth(spec: PaneSpec, width: number): number {
  return Math.round(Math.min(spec.max, Math.max(spec.min, width)));
}
export function readPaneWidth(storage: PreferenceStorage, spec: PaneSpec): number {
  const stored = storage.getItem(spec.key);
  if (stored === null) return spec.initial;
  const width = Number(stored);
  if (Number.isInteger(width) && width >= spec.min && width <= spec.max) return width;
  storage.removeItem(spec.key);
  return spec.initial;
}
export function usePaneWidth(storage: PreferenceStorage, spec: PaneSpec): PaneWidth {
  const [width, setWidth] = useState(() => readPaneWidth(storage, spec));
  const current = useRef(width);
  const set = (next: number) => { current.current = next; setWidth(next); };
  return {
    width, min: spec.min, max: spec.max,
    resize: next => set(clampWidth(spec, next)),
    commit: () => {
      if (current.current === spec.initial) storage.removeItem(spec.key);
      else storage.setItem(spec.key, String(current.current));
    },
    reset: () => { set(spec.initial); storage.removeItem(spec.key); },
  };
}

export function useMachine(storage: PreferenceStorage): [string, (machine: string) => void] {
  const [machine, setMachine] = useState(() => storage.getItem(machineKey) ?? '');
  return [machine, next => {
    if (next === '') storage.removeItem(machineKey);
    else storage.setItem(machineKey, next);
    setMachine(next);
  }];
}
