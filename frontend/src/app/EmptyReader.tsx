import { Icon } from '../components/ui/Icon.tsx';
import { format, labels } from '../lib/i18n.ts';

export function EmptyReader({ ready, hasProjects, agentText, onSearch, onAddProject }: {
  ready: boolean; hasProjects: boolean; agentText: string; onSearch: () => void; onAddProject: () => void;
}) {
  if (!ready) return <section className="reader empty-reader" />;
  return <section className="reader empty-reader">
    <h1>{hasProjects ? labels.pickSession : labels.welcome}</h1>
    <p className="muted">{hasProjects ? labels.pickSessionNotice : format(labels.welcomeNotice, { agents: agentText })}</p>
    {hasProjects ? <button className="primary-button" onClick={onSearch}><Icon name="search" />{labels.search}</button> :
      <button className="primary-button" onClick={onAddProject}><Icon name="folderPlus" />{labels.addProject}</button>}
  </section>;
}
