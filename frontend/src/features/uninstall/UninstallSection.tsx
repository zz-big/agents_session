import './uninstall.css';
import { useEffect, useRef, useState } from 'react';
import type { Integrations } from '../../domain/integration.ts';
import type { UninstallRequest, UninstallResult } from '../../domain/uninstall.ts';
import { useAsync, useLatestSignal } from '../../lib/async.ts';
import { toError } from '../../lib/errors.ts';
import { labels } from '../../lib/i18n.ts';
import { AlertText, PhaseStatus, RowButton } from '../../components/ui/Status.tsx';

export interface UninstallGateway {
  integrations(signal: AbortSignal): Promise<Integrations>;
  uninstall(request: UninstallRequest, signal: AbortSignal): Promise<UninstallResult>;
}

function keptPaths({ command, skills }: Integrations): readonly string[] {
  return [...new Set([command, ...skills].filter(entry => entry.state === 'foreign').map(entry => entry.path))];
}

function UninstallDialog({ gateway, onClose }: { gateway: UninstallGateway; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [deleteData, setDeleteData] = useState(false);
  const [busy, setBusy] = useState<string | null>(null);
  const [retrySkipsSignOut, setRetrySkipsSignOut] = useState(false);
  const [problem, setProblem] = useState<UninstallResult | null>(null), [error, setError] = useState<Error | null>(null);
  const integrations = useAsync(signal => gateway.integrations(signal), [gateway]);
  const latest = useLatestSignal();
  useEffect(() => { const element = dialog.current; if (element && !element.open) element.showModal(); }, []);
  const kept = integrations.phase === 'ready' ? keptPaths(integrations.value) : [];
  async function uninstall(skipSignOut: boolean) {
    const signal = latest.next();
    setBusy(skipSignOut && !retrySkipsSignOut ? 'skip' : 'uninstall'); setError(null); setProblem(null); setRetrySkipsSignOut(skipSignOut);
    try {
      const result = await gateway.uninstall({ deleteData, skipSignOut }, signal);
      if (signal.aborted || !(result.signOutError || result.trashError)) return;
      setProblem(result);
      if (result.trashError) setRetrySkipsSignOut(true);
    } catch (cause) {
      if (signal.aborted) return;
      setError(toError(cause));
    }
    setBusy(null);
  }
  return <dialog ref={dialog} className="uninstall-dialog" aria-labelledby="uninstall-title" onClose={onClose}
    onCancel={event => { if (busy !== null) event.preventDefault(); }}>
    <h2 id="uninstall-title">{labels.uninstall}</h2>
    <p>{labels.uninstallSteps}</p>
    <PhaseStatus state={integrations} />
    {kept.length > 0 && <div><p>{labels.uninstallKept}</p><ul>{kept.map(path => <li key={path}><small>{path}</small></li>)}</ul></div>}
    <label className="uninstall-data">
      <input type="checkbox" checked={deleteData} disabled={busy !== null} onChange={event => setDeleteData(event.target.checked)} />
      <span>{labels.uninstallData}<small>{labels.uninstallDataHint}</small></span>
    </label>
    {problem?.signOutError && <AlertText>{labels.uninstallSignOutFailed}<small>{problem.signOutError}</small></AlertText>}
    {problem?.trashError && <AlertText>{labels.uninstallTrashFailed}<small>{problem.trashError}</small></AlertText>}
    {error && <AlertText>{error.message}</AlertText>}
    <div className="uninstall-actions">
      <RowButton busy={busy} busyKey="cancel" onClick={() => dialog.current?.close()}>{labels.cancel}</RowButton>
      {problem?.signOutError && <RowButton busy={busy} busyKey="skip" onClick={() => { void uninstall(true); }}>{labels.uninstallSkipSignOut}</RowButton>}
      <RowButton busy={busy} busyKey="uninstall" primary onClick={() => { void uninstall(retrySkipsSignOut); }}>{problem || error ? labels.retry : labels.uninstall}</RowButton>
    </div>
  </dialog>;
}

export function UninstallSection({ gateway }: { gateway: UninstallGateway }) {
  const [open, setOpen] = useState(false);
  return <section className="settings-section" aria-label={labels.uninstall}>
    <button className="row-button" onClick={() => setOpen(true)}>{labels.uninstall}</button>
    {open && <UninstallDialog gateway={gateway} onClose={() => setOpen(false)} />}
  </section>;
}
