import type { ReactNode } from 'react';
import { labels } from '../lib/i18n.ts';
import { Icon } from '../components/ui/Icon.tsx';
import { ResizeHandle, type PaneWidth } from '../components/ui/ResizeHandle.tsx';

type SidebarProps = {
  open: boolean;
  pane: PaneWidth;
  children: ReactNode;
  onSettings: () => void;
  onToggle: (open: boolean) => void;
  onSearch: () => void;
  onAddProject: (() => void) | null;
  machine: ReactNode;
};

export function Sidebar({ open, pane, children, machine, onSettings, onToggle, onSearch, onAddProject }: SidebarProps) {
  return <>
    <button className="sidebar-reopen" onClick={() => onToggle(true)} aria-label={labels.expandSidebar} aria-expanded="false" aria-controls="app-sidebar"><Icon name="panel" /></button>
    <aside id="app-sidebar" className="sidebar" hidden={!open} aria-label={labels.sidebar}>
      <header className="sidebar-header">
        <button aria-label={labels.collapseSidebar} title={labels.collapseSidebar} aria-expanded="true" aria-controls="app-sidebar" onClick={() => onToggle(false)}><Icon name="panel" /></button>
      </header>
      <nav className="sidebar-nav" aria-label={labels.navigation}>
        <button onClick={onSearch}><Icon name="search" /><span>{labels.search}</span><kbd>⌘K</kbd></button>
        {onAddProject && <button onClick={onAddProject}><Icon name="folderPlus" /><span>{labels.addProject}</span></button>}
      </nav>
      <h2 className="sidebar-label">{labels.projects}</h2>
      <div className="sidebar-content">{children}</div>
      <footer className="sidebar-footer">
        {machine}
        <button className="settings-trigger" onClick={onSettings} aria-label={labels.settings} title={labels.settings}><Icon name="settings" /></button>
      </footer>
      <ResizeHandle pane={pane} edge="end" label={labels.resizeSidebar} />
    </aside>
  </>;
}
