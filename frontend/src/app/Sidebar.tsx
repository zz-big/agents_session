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
  onHome: () => void;
  onSearch: () => void;
  onConnect: () => void;
};

// Window chrome and application preferences belong to the shell, not to
// session browsing. The same toggle remains reachable when content is hidden.
export function Sidebar({ open, children, theme, onTheme, onToggle, onHome, onSearch, onConnect }: SidebarProps) {
  return <>
    <nav className="icon-rail" aria-label={labels.navigation}>
      <button aria-label={labels.home} title={labels.home} aria-current="page" onClick={onHome}><Icon name="home" /></button>
      <footer className="rail-footer">
        <button className="settings-trigger" popoverTarget="app-settings" aria-label={labels.settings} title={labels.settings}><Icon name="settings" /></button>
      </footer>
      <div id="app-settings" className="settings-popover" popover="auto">
        <h2>{labels.settings}</h2>
        <label>{labels.appearance}<select value={theme} onChange={event => {
          const value = event.target.value;
          if (value === 'system' || value === 'light' || value === 'dark') onTheme(value);
          else throw new Error('desktop: invalid theme choice');
        }}><option value="system">{labels.systemTheme}</option><option value="light">{labels.lightTheme}</option><option value="dark">{labels.darkTheme}</option></select></label>
        <button onClick={event => { event.currentTarget.closest<HTMLElement>('[popover]')?.hidePopover(); onConnect(); }}><Icon name="plus" />{labels.connectProject}</button>
        <p className="muted">{labels.localOnly}</p>
      </div>
    </nav>
    <button className="sidebar-reopen" onClick={() => onToggle(true)} aria-label={labels.expandSidebar} aria-expanded="false" aria-controls="app-sidebar"><Icon name="panel" /></button>
    <aside id="app-sidebar" className="sidebar" hidden={!open} aria-label={labels.sidebar}>
      <header className="sidebar-header">
        <button aria-label={labels.collapseSidebar} aria-expanded="true" aria-controls="app-sidebar" onClick={() => onToggle(false)}><Icon name="panel" /></button>
        <div className="sidebar-actions">
          <button aria-label={labels.connectProject} title={labels.connectProject} onClick={onConnect}><Icon name="plus" /></button>
          <button aria-label={labels.search} title={labels.search} onClick={onSearch}><Icon name="search" /></button>
        </div>
      </header>
      <div className="sidebar-content">{children}</div>

    </aside>
  </>;
}
