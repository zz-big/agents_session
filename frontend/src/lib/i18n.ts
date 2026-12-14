import zh from '../../../i18n/desktop.zh-CN.json' with { type: 'json' };
import en from '../../../i18n/desktop.en.json' with { type: 'json' };

export const languages = ['system', 'zh-CN', 'en'] as const;
export type Language = typeof languages[number];
export type Locale = Exclude<Language, 'system'>;
export const languageKey = 'asx.language';

const catalogs: Readonly<Record<Locale, typeof zh>> = { 'zh-CN': zh, en };

export function isLanguage(value: unknown): value is Language {
  return languages.includes(value as Language);
}
export function resolveLocale(language: Language, preferred: readonly string[]): Locale {
  if (language !== 'system') return language;
  return preferred[0]?.toLowerCase().startsWith('zh') ? 'zh-CN' : 'en';
}
function storedLanguage(): Language {
  const value = typeof localStorage === 'undefined' ? null : localStorage.getItem(languageKey);
  return isLanguage(value) ? value : 'system';
}

export const locale = resolveLocale(storedLanguage(), typeof navigator === 'undefined' ? [] : navigator.languages);
export const labels = catalogs[locale];
export function format(template: string, values: Readonly<Record<string, string | number>>): string {
  return template.replace(/\{(\w+)\}/g, (_, name: string) => {
    const value = values[name];
    if (value === undefined) throw new Error(`i18n: missing value for {${name}}`);
    return String(value);
  });
}
