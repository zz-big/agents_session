import './machines.css';
import { useState, type FormEvent } from 'react';
import { Icon } from '../../components/ui/Icon.tsx';
import { useAsync, useLatestSignal } from '../../lib/async.ts';
import { toError } from '../../lib/errors.ts';
import { labels } from '../../lib/i18n.ts';
import type { Machines } from './useMachines.ts';

export function MachineSettings({ machines }: { machines: Machines }) {
  const [name, setName] = useState('');
  const [busy, setBusy] = useState<string | null>(null), [error, setError] = useState<Error | null>(null);
  const latest = useLatestSignal();
  const hosts = machines.list.phase === 'ready' ? machines.list.value : null;
  const found = useAsync(machines.discover, [machines.discover, hosts]);
  async function act(key: string, action: (signal: AbortSignal) => Promise<void>) {
    const signal = latest.next();
    setBusy(key); setError(null);
    try { await action(signal); } catch (cause) { if (!signal.aborted) setError(toError(cause)); }
    finally { if (!signal.aborted) setBusy(null); }
  }
  const add = (host: string) => act(`add:${host}`, async signal => { await machines.add(host, signal); if (!signal.aborted && host === name.trim()) setName(''); });
  const submit = (event: FormEvent) => { event.preventDefault(); const host = name.trim(); if (host) void add(host); };
  const button = (key: string, label: string, run: () => void, primary = false) =>
    <button className={primary ? 'row-button row-button-primary' : 'row-button'} disabled={busy !== null} aria-busy={busy === key} onClick={run}>{label}</button>;
  return <section className="settings-section machine-settings" aria-labelledby="settings-machines">
    <h2 id="settings-machines">{labels.otherMachines}</h2>
    {error && <p className="remote-alert" role="alert">{error.message}</p>}
    {machines.list.phase === 'loading' && <p className="muted" role="status">{labels.loading}</p>}
    {machines.list.phase === 'failed' && <p role="alert">{machines.list.error.message}</p>}
    {hosts && (hosts.length === 0 ? <p className="muted">{labels.noMachines}</p> : <ul className="list-card">
      {hosts.map(host => <li key={host} className="list-row">
        <Icon name="laptop" /><span className="list-text"><span>{host}</span></span>
        {button(`remove:${host}`, labels.machineRemove, () => { void act(`remove:${host}`, signal => machines.remove(host, signal)); })}
      </li>)}
    </ul>)}
    {found.phase === 'ready' && found.value.length > 0 && <>
      <h3>{labels.machinesFound}</h3>
      <ul className="list-card">
        {found.value.map(host => <li key={host} className="list-row">
          <Icon name="laptop" /><span className="list-text"><span>{host}</span></span>
          {button(`add:${host}`, labels.machineAdd, () => { void add(host); }, true)}
        </li>)}
      </ul>
    </>}
    <form className="machine-add" onSubmit={submit}>
      <input value={name} onChange={event => setName(event.target.value)} placeholder={labels.machineNamePlaceholder} aria-label={labels.machineName} spellCheck={false} autoCapitalize="off" autoCorrect="off" />
      <button type="submit" className="row-button" disabled={busy !== null || name.trim() === ''} aria-busy={busy === `add:${name.trim()}`}>{labels.machineAdd}</button>
    </form>
  </section>;
}
