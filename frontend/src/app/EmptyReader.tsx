import { Icon } from '../components/ui/Icon.tsx';
import { format, labels } from '../lib/i18n.ts';

export function EmptyReader({ ready, hasProjects, agentText, onSearch, onAddProject }: {
  ready: boolean; hasProjects: boolean; agentText: string; onSearch: () => void; onAddProject: (() => void) | null;
}) {
  if (!ready) return <section className="reader empty-reader" />;
  return <section className="reader empty-reader">
    {hasProjects && <h1>{labels.pickSession}</h1>}
    <p className="muted">{hasProjects ? labels.pickSessionNotice : onAddProject ? format(labels.welcomeNotice, { agents: agentText }) : labels.noProjects}</p>
    {hasProjects ? <button className="primary-button" onClick={onSearch}><Icon name="search" />{labels.search}</button> :
      onAddProject && <button className="primary-button" onClick={onAddProject}><Icon name="folderPlus" />{labels.addProject}</button>}
  </section>;
}
