import { useEffect, useRef, useState } from 'react';
import labels from '../../../../i18n/desktop.zh-CN.json' with { type: 'json' };
import { Icon } from '../../components/ui/Icon.tsx';
import { ProviderIcon } from '../../components/ui/ProviderIcon.tsx';
import type { ProjectGateway, ProjectSnapshot } from './projects.ts';

type Resource =
  | { phase: 'loading' }
  | { phase: 'failed'; error: Error }
  | { phase: 'ready'; snapshot: ProjectSnapshot; error: Error | null }
  | { phase: 'saving'; snapshot: ProjectSnapshot };
const asError = (cause: unknown) => cause instanceof Error ? cause : new Error(String(cause));

export function ProjectPicker({ gateway, initial, onChanged, onClose }: {
  gateway: ProjectGateway;
  initial: ProjectSnapshot | null;
  onChanged: (snapshot: ProjectSnapshot) => void;
  onClose: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null), lifetime = useRef<AbortController | null>(null);
  const [resource, setResource] = useState<Resource>(initial ? { phase: 'ready', snapshot: initial, error: null } : { phase: 'loading' });
  const [selected, setSelected] = useState(new Set(initial?.selected ?? []));
  async function reload(signal: AbortSignal) {
    setResource({ phase: 'loading' });
    try {
      const snapshot = await gateway.projects(signal);
      if (!signal.aborted) { setSelected(new Set(snapshot.selected)); setResource({ phase: 'ready', snapshot, error: null }); }
    } catch (cause) { if (!signal.aborted) setResource({ phase: 'failed', error: asError(cause) }); }
  }
  useEffect(() => {
    const element = dialog.current, previous = document.activeElement, controller = new AbortController();
    lifetime.current = controller; element?.showModal(); void reload(controller.signal);
    return () => {
      controller.abort(); element?.close();
      if (previous instanceof HTMLElement && previous.isConnected) previous.focus();
    };
  }, [gateway]);
  async function save() {
    if (resource.phase !== 'ready' || !lifetime.current) return;
    const snapshot = resource.snapshot, signal = lifetime.current.signal;
    setResource({ phase: 'saving', snapshot });
    try {
      const result = await gateway.selectProjects([...selected], signal);
      if (!signal.aborted) { onChanged(result); onClose(); }
    } catch (cause) { if (!signal.aborted) setResource({ phase: 'ready', snapshot, error: asError(cause) }); }
  }
  const snapshot = resource.phase === 'ready' || resource.phase === 'saving' ? resource.snapshot : null;
  const saving = resource.phase === 'saving';
  const changed = snapshot !== null && (selected.size !== snapshot.selected.length || snapshot.selected.some(path => !selected.has(path)));
  return <dialog ref={dialog} className="project-picker" aria-labelledby="project-picker-title" aria-describedby="project-picker-description" onCancel={event => { if (saving) event.preventDefault(); else onClose(); }}>
    <header><h2 id="project-picker-title">{labels.connectProject}</h2><button aria-label={labels.close} disabled={saving} onClick={onClose}><Icon name="close" /></button></header>
    <p id="project-picker-description" className="muted">{labels.projectConnectionNotice}</p>
    {resource.phase === 'loading' && <p role="status">{labels.discoveringProjects}</p>}
    {resource.phase === 'failed' && <div role="alert"><p>{resource.error.message}</p><button onClick={() => { if (lifetime.current) void reload(lifetime.current.signal); }}>{labels.retry}</button></div>}
    {snapshot && <div className="project-choices">{snapshot.projects.map(project => <label key={project.cwd}>
      <input type="checkbox" checked={selected.has(project.cwd)} disabled={saving || (!project.available && !snapshot.selected.includes(project.cwd))} onChange={event => {
        const checked = event.target.checked;
        setSelected(previous => { const next = new Set(previous); if (checked) next.add(project.cwd); else next.delete(project.cwd); return next; });
      }} />
      <Icon name="folder" /><span>{project.cwd.split('/').filter(Boolean).at(-1)}<small>{project.cwd}{!project.available && ` · ${labels.projectUnavailable}`}</small></span>
      <span className="project-agents">{project.agents.map(agent => <ProviderIcon key={agent} provider={agent === 'codex' || agent === 'claudecode' ? agent : 'unknown'} />)}</span>
    </label>)}{snapshot.projects.length === 0 && <p>{labels.noDiscoveredProjects}</p>}</div>}
    {snapshot && snapshot.issues.length > 0 && <details className="project-issues"><summary>{labels.sourceIssues}</summary>{snapshot.issues.map((issue, index) => <p key={index}><code>{issue.path}</code><br />{issue.message}</p>)}</details>}
    {resource.phase === 'ready' && resource.error && <p role="alert">{resource.error.message}</p>}
    <footer><button disabled={saving} onClick={onClose}>{labels.cancel}</button><button className="primary-button" disabled={resource.phase !== 'ready' || !changed} onClick={() => { void save(); }}>{saving ? labels.savingProjects : selected.size === 0 && (snapshot?.selected.length ?? 0) > 0 ? labels.stopProjectCapture : labels.saveProjects}</button></footer>
  </dialog>;
}
