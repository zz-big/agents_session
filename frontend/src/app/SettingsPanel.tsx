import './settings.css';
import { useEffect, useRef } from 'react';
import { Icon } from '../components/ui/Icon.tsx';
import { labels } from '../lib/i18n.ts';
import { themes, type Theme } from './preferences.ts';

const themeLabels: Readonly<Record<Theme, string>> = { system: labels.systemTheme, light: labels.lightTheme, dark: labels.darkTheme };

function Swatch({ scheme }: { scheme: 'light' | 'dark' }) {
  return <span className="theme-swatch" data-scheme={scheme}><i className="swatch-side" /><i className="swatch-main"><b /><b /></i></span>;
}

export function SettingsPanel({ theme, onTheme, onClose }: { theme: Theme; onTheme: (theme: Theme) => void; onClose: () => void }) {
  const back = useRef<HTMLButtonElement>(null);
  const close = useRef(onClose); close.current = onClose;
  useEffect(() => {
    back.current?.focus();
    const keydown = (event: KeyboardEvent) => { if (event.key === 'Escape' && !event.defaultPrevented && !(event.target instanceof Element && event.target.closest('dialog'))) close.current(); };
    window.addEventListener('keydown', keydown);
    return () => window.removeEventListener('keydown', keydown);
  }, []);
  return <section className="settings-page" aria-labelledby="settings-title">
    <header className="settings-header">
      <button ref={back} className="settings-back" onClick={onClose}><Icon name="back" /><span>{labels.back}</span></button>
    </header>
    <div className="settings-scroll">
      <div className="settings-content">
        <h1 id="settings-title">{labels.settings}</h1>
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
        <section className="settings-section" aria-labelledby="settings-about">
          <h2 id="settings-about">{labels.about}</h2>
          <p className="muted">{labels.localOnly}</p>
        </section>
      </div>
    </div>
  </section>;
}
