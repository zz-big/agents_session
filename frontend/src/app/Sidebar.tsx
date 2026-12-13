import type { ReactNode } from 'react';
import labels from '../../../i18n/desktop.zh-CN.json' with { type: 'json' };
import { Icon } from '../components/ui/Icon.tsx';

export type Theme = 'system' | 'light' | 'dark';
type SidebarProps = {
  open: boolean;
  children: ReactNode;
  theme: Theme;
  onTheme: (theme: Theme) => void;
  onToggle: (open: boolean) => void;
  onSearch: () => void;
  onAddProject: () => void;
};

export function Sidebar({ open, children, theme, onTheme, onToggle, onSearch, onAddProject }: SidebarProps) {
  return <>
    <button className="sidebar-reopen" onClick={() => onToggle(true)} aria-label={labels.expandSidebar} aria-expanded="false" aria-controls="app-sidebar"><Icon name="panel" /></button>
    <aside id="app-sidebar" className="sidebar" hidden={!open} aria-label={labels.sidebar}>
      <header className="sidebar-header">
        <button aria-label={labels.collapseSidebar} title={labels.collapseSidebar} aria-expanded="true" aria-controls="app-sidebar" onClick={() => onToggle(false)}><Icon name="panel" /></button>
      </header>
      <nav className="sidebar-nav" aria-label={labels.navigation}>
        <button onClick={onSearch}><Icon name="search" /><span>{labels.search}</span><kbd>⌘K</kbd></button>
        <button onClick={onAddProject}><Icon name="folderPlus" /><span>{labels.addProject}</span></button>
      </nav>
      <h2 className="sidebar-label">{labels.sessions}</h2>
      <div className="sidebar-content">{children}</div>
      <footer className="sidebar-footer">
        <button className="settings-trigger" popoverTarget="app-settings" aria-label={labels.settings} title={labels.settings}><Icon name="settings" /><span>{labels.settings}</span></button>
        <div id="app-settings" className="settings-popover" popover="auto">
          <label>{labels.appearance}<select value={theme} onChange={event => {
            const value = event.target.value;
            if (value === 'system' || value === 'light' || value === 'dark') onTheme(value);
            else throw new Error('desktop: invalid theme choice');
          }}><option value="system">{labels.systemTheme}</option><option value="light">{labels.lightTheme}</option><option value="dark">{labels.darkTheme}</option></select></label>
          <p className="muted">{labels.localOnly}</p>
        </div>
      </footer>
    </aside>
  </>;
}
