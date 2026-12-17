import './settings.css';
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { Icon, type IconName } from '../components/ui/Icon.tsx';
import { labels, languages, type Language } from '../lib/i18n.ts';
import { themes, type Theme } from './preferences.ts';

const themeLabels: Readonly<Record<Theme, string>> = { system: labels.system, light: labels.lightTheme, dark: labels.darkTheme };

function Swatch({ scheme }: { scheme: 'light' | 'dark' }) {
  return <span className="theme-swatch" data-scheme={scheme}><i className="swatch-side" /><i className="swatch-main"><b /><b /></i></span>;
}

const settingsSections = ['general', 'projects', 'integrations', 'remote', 'about'] as const;
type SettingsSection = typeof settingsSections[number];
const sectionLabels: Readonly<Record<SettingsSection, string>> = { general: labels.general, projects: labels.projects, integrations: labels.integrations, remote: labels.remoteAccess, about: labels.about };
const sectionIcons: Readonly<Record<SettingsSection, IconName>> = { general: 'settings', projects: 'folder', integrations: 'terminal', remote: 'devices', about: 'info' };
const languageLabels: Readonly<Record<Language, string>> = { system: labels.system, ...labels.languageNames };

type SettingsContent = {
  theme: Theme; onTheme: (theme: Theme) => void;
  language: Language; onLanguage: (language: Language) => void;
  projects: ReactNode; integrations: ReactNode; remote: ReactNode; uninstall: ReactNode;
};

export function SettingsPanel({ onClose, ...content }: SettingsContent & { onClose: () => void }) {
  const [section, setSection] = useState<SettingsSection>('general');
  const back = useRef<HTMLButtonElement>(null);
  const close = useRef(onClose); close.current = onClose;
  useEffect(() => {
    back.current?.focus();
    const keydown = (event: KeyboardEvent) => { if (event.key === 'Escape' && !event.defaultPrevented && !(event.target instanceof Element && event.target.closest('dialog'))) close.current(); };
    window.addEventListener('keydown', keydown);
    return () => window.removeEventListener('keydown', keydown);
  }, []);
  return <section className="settings-page" aria-label={labels.settings}>
    <nav className="settings-nav" aria-label={labels.settings}>
      <button ref={back} className="settings-back" onClick={onClose}><Icon name="back" /><span>{labels.back}</span></button>
      <ul>
        {settingsSections.map(id => <li key={id}>
          <button className="settings-nav-item" aria-current={section === id ? 'page' : undefined} onClick={() => setSection(id)}>
            <Icon name={sectionIcons[id]} /><span>{sectionLabels[id]}</span>
          </button>
        </li>)}
      </ul>
    </nav>
    <div className="settings-scroll">
      <SettingsSectionBody section={section} {...content} />
    </div>
  </section>;
}

function SettingsSectionBody({ section, theme, onTheme, language, onLanguage, projects, integrations, remote, uninstall }: SettingsContent & { section: SettingsSection }) {
  return <div className="settings-content">
    <h1>{sectionLabels[section]}</h1>
    {section === 'general' && <>
      <section className="settings-section" aria-labelledby="settings-language">
        <h2 id="settings-language">{labels.language}</h2>
        <div className="segmented" role="radiogroup" aria-labelledby="settings-language">
          {languages.map(option => <label key={option} className="segment">
            <input type="radio" name="language" value={option} checked={language === option} onChange={() => onLanguage(option)} />
            <span>{languageLabels[option]}</span>
          </label>)}
        </div>
      </section>
      <section className="settings-section" aria-labelledby="settings-appearance">
        <h2 id="settings-appearance">{labels.appearance}</h2>
        <div className="theme-options" role="radiogroup" aria-labelledby="settings-appearance">
          {themes.map(option => <label key={option} className="theme-option">
            <input type="radio" name="theme" value={option} checked={theme === option} onChange={() => onTheme(option)} />
            <span className="theme-preview">{option === 'system' ? <><Swatch scheme="light" /><Swatch scheme="dark" /></> : <Swatch scheme={option} />}</span>
            <span>{themeLabels[option]}</span>
          </label>)}
        </div>
      </section>
      {uninstall}
    </>}
    {section === 'projects' && projects}
    {section === 'integrations' && integrations}
    {section === 'remote' && remote}
    {section === 'about' && <p className="muted">{labels.localOnly}</p>}
  </div>;
}
