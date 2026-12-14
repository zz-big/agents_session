import './projects.css';
import { Icon } from '../../components/ui/Icon.tsx';
import { folderName } from '../../lib/format.ts';
import { labels } from '../../lib/i18n.ts';
import type { ProjectsState } from './useProjects.ts';

export function ProjectFolders({ state, onAdd, onRemove, onRetry }: {
  state: ProjectsState;
  onAdd: () => void;
  onRemove: (path: string) => void;
  onRetry: () => void;
}) {
  const selected = state.phase === 'ready' ? state.selection.selected : null;
  return <div className="project-folders">
    {state.phase === 'loading' && <p className="muted" role="status">{labels.loading}</p>}
    {state.phase === 'failed' && <p role="alert">{state.error.message} <button onClick={onRetry}>{labels.retry}</button></p>}
    {selected && selected.length === 0 && <p className="muted">{labels.noProjects}</p>}
    {selected && selected.length > 0 && <ul className="list-card">
      {selected.map(path => <li key={path} className="list-row">
        <Icon name="folder" />
        <span className="list-text"><span>{folderName(path)}</span><small title={path}>{path}</small></span>
        <button className="row-button" onClick={() => onRemove(path)} aria-label={`${labels.removeProject} ${folderName(path)}`} title={labels.removeProjectHint}>{labels.remove}</button>
      </li>)}
    </ul>}
    <button className="folder-add" onClick={onAdd} disabled={!selected}><Icon name="folderPlus" />{labels.addProject}</button>
  </div>;
}
