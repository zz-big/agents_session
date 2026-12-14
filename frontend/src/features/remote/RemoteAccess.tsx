import './remote.css';
import { useEffect, useState, type FormEvent, type ReactNode } from 'react';
import type { DeviceStatus, RemoteAccess, RemoteDevice } from '../../domain/remote.ts';
import { useLatestSignal, type Phase } from '../../lib/async.ts';
import { useClock } from '../../lib/clock.ts';
import { toError } from '../../lib/errors.ts';
import { relativeTime } from '../../lib/format.ts';
import { labels } from '../../lib/i18n.ts';
import { addProblemText, isOnline, probeText, type Probe } from './machines.ts';
import { actionKey, type RemoteAction, type RemoteGateway } from './remote.ts';
import type { Machines } from './useMachines.ts';
import { useRemoteAccess, type RemoteAccessState } from './useRemoteAccess.ts';

type Button = (action: RemoteAction, label: string, primary?: boolean) => ReactNode;

type Line = Readonly<{ text: string; alert: boolean }>;

function accessLine(access: RemoteAccess): Line | null {
  if (access.stalled || access.state === 'failed') return { text: labels.remoteCannotConnect, alert: true };
  switch (access.state) {
    case 'off': return null;
    case 'starting': return { text: labels.remoteStarting, alert: false };
    case 'login': return { text: access.loginUrl ? labels.remoteNeedsLogin : labels.remoteStarting, alert: false };
    case 'running': return { text: access.address, alert: false };
  }
}

const statusLabels: Readonly<Record<DeviceStatus, string | null>> = {
  own: null, allowed: null, waiting: labels.remoteStatusWaiting, blocked: labels.remoteStatusBlocked,
};

function deviceLine(d: RemoteDevice): string {
  return [d.status === 'own' ? null : d.user, statusLabels[d.status]].filter(part => part !== null).map(part => `${part} · `).join('');
}
const waitingFirst = (devices: readonly RemoteDevice[]) => [...devices].sort((a, b) => Number(b.status === 'waiting') - Number(a.status === 'waiting'));

function deviceActions(d: RemoteDevice, button: Button): ReactNode {
  const allow = { kind: 'allow', id: d.id } as const, block = { kind: 'block', id: d.id } as const;
  switch (d.status) {
    case 'waiting': return <>{button(allow, labels.remoteAllow, true)}{button(block, labels.remoteBlock)}</>;
    case 'blocked': return button(allow, labels.remoteAllow);
    default: return button(block, labels.remoteBlock);
  }
}

export function RemoteAccessView({ state, now, onApply, onRetry }: { state: RemoteAccessState; now: number; onApply: (action: RemoteAction) => void; onRetry: () => void }) {
  if (state.phase === 'loading') return <p className="muted" role="status">{labels.loading}</p>;
  if (state.phase === 'failed') return <p role="alert">{state.error.message} <button onClick={onRetry}>{labels.retry}</button></p>;
  const access = state.value, line = accessLine(access), on = access.state !== 'off';
  const button: Button = (action, label, primary = false) =>
    <button key={actionKey(action)} className={primary ? 'row-button row-button-primary' : 'row-button'} disabled={state.busy !== null} aria-busy={state.busy === actionKey(action)} onClick={() => onApply(action)}>{label}</button>;
  return <>
    <ul className="list-card">
      <li className="list-row">
        <span className="list-text">
          <span id="remote-allow">{labels.remoteAllowAccess}</span>
          {line && <small className={line.alert ? 'remote-alert' : undefined} role={line.alert ? 'alert' : 'status'} title={access.error || undefined}>{line.text}</small>}
        </span>
        {access.state === 'login' && access.loginUrl && !access.stalled && button({ kind: 'login' }, labels.remoteSignIn, true)}
        <button className="switch" role="switch" aria-checked={on} aria-labelledby="remote-allow" disabled={state.busy !== null}
          aria-busy={state.busy === 'enable' || state.busy === 'disable'} onClick={() => onApply({ kind: on ? 'disable' : 'enable' })} />
      </li>
      {waitingFirst(access.devices).map(d => <li key={d.id} className={`list-row remote-device remote-device-${d.status}`}>
        <span className={`dot dot-${d.status}`} aria-hidden="true" />
        <span className="list-text">
          <span>{d.name}</span>
          <small>{deviceLine(d)}<time dateTime={d.lastSeen}>{relativeTime(d.lastSeen, now)}</time></small>
        </span>
        <span className="remote-actions">{deviceActions(d, button)}</span>
      </li>)}
    </ul>
    {state.error && <p className="remote-alert" role="alert">{state.error.message}</p>}
    {(access.state === 'running' || access.state === 'failed') && <p><button className="link-button" disabled={state.busy !== null} aria-busy={state.busy === 'forget'} onClick={() => onApply({ kind: 'forget' })}>{labels.remoteForget}</button></p>}
  </>;
}

export type OutboundProps = {
  hosts: Phase<readonly string[]>;
  probes: ReadonlyMap<string, Probe>;
  found: Phase<readonly string[]>;
  discovering: boolean;
  name: string;
  busy: string | null;
  problem: string | null;
  onName: (name: string) => void;
  onAdd: (host: string) => void;
  onRemove: (host: string) => void;
};

export function OutboundView({ hosts, probes, found, discovering, name, busy, problem, onName, onAdd, onRemove }: OutboundProps) {
  const submit = (event: FormEvent) => { event.preventDefault(); if (name.trim()) onAdd(name.trim()); };
  const row = (host: string, sub: ReactNode, online: boolean, action: ReactNode) => <li key={host} className="list-row">
    <span className={online ? 'dot dot-own' : 'dot'} aria-hidden="true" />
    <span className="list-text"><span className={online ? undefined : 'muted'}>{host}</span>{sub}</span>
    {action}
  </li>;
  const button = (key: string, label: string, run: () => void, primary = false) =>
    <button className={primary ? 'row-button row-button-primary' : 'row-button'} disabled={busy !== null} aria-busy={busy === key} onClick={run}>{label}</button>;
  return <>
    {hosts.phase === 'loading' && <p className="muted" role="status">{labels.loading}</p>}
    {hosts.phase === 'failed' && <p role="alert">{hosts.error.message}</p>}
    {hosts.phase === 'ready' && <ul className="list-card">
      {hosts.value.length === 0 && <li className="list-row"><span className="list-text muted">{labels.noMachines}</span></li>}
      {hosts.value.map(host => {
        const probe = probes.get(host);
        return row(host, <small title={probe !== undefined && probe !== 'checking' ? probe.error || undefined : undefined}>{probeText(probe)}</small>, isOnline(probe),
          button(`remove:${host}`, labels.machineRemove, () => onRemove(host)));
      })}
    </ul>}
    <h3 className="remote-subtitle">{labels.machinesFound}</h3>
    <ul className="list-card">
      {!discovering && <li className="list-row"><span className="list-text muted">{labels.machinesFoundHint}</span></li>}
      {found.phase === 'failed' && <li className="list-row"><span className="list-text remote-alert" role="alert">{found.error.message}</span></li>}
      {found.phase === 'ready' && found.value.map(host => row(host, null, true, button(`add:${host}`, labels.machineAdd, () => onAdd(host), true)))}
      <li className="list-row">
        <form className="machine-add" onSubmit={submit}>
          <input value={name} onChange={event => onName(event.target.value)} placeholder={labels.machineNamePlaceholder} aria-label={labels.machineName} spellCheck={false} autoCapitalize="off" autoCorrect="off" />
          <button type="submit" className="row-button" disabled={busy !== null || name.trim() === ''} aria-busy={busy === `add:${name.trim()}`}>{labels.machineAdd}</button>
        </form>
      </li>
    </ul>
    {problem && <p className="remote-alert" role="alert">{problem}</p>}
  </>;
}

const discoveryIntervalMs = 10_000;

function useDiscovery(discover: Machines['discover'], hosts: readonly string[] | null, discovering: boolean): Phase<readonly string[]> {
  const [found, setFound] = useState<Phase<readonly string[]>>({ phase: 'ready', value: [] });
  useEffect(() => {
    if (!discovering) { setFound({ phase: 'ready', value: [] }); return; }
    const controller = new AbortController();
    const run = () => discover(controller.signal).then(
      value => { if (!controller.signal.aborted) setFound({ phase: 'ready', value }); },
      cause => { if (!controller.signal.aborted) setFound({ phase: 'failed', error: toError(cause) }); });
    void run();
    const timer = setInterval(() => { void run(); }, discoveryIntervalMs);
    return () => { controller.abort(); clearInterval(timer); };
  }, [discover, hosts, discovering]);
  return found;
}

function Outbound({ machines, discovering }: { machines: Machines; discovering: boolean }) {
  const [name, setName] = useState('');
  const [busy, setBusy] = useState<string | null>(null), [problem, setProblem] = useState<string | null>(null);
  const latest = useLatestSignal();
  useEffect(() => { void machines.refresh(); }, []);
  const hosts = machines.list.phase === 'ready' ? machines.list.value : null;
  const found = useDiscovery(machines.discover, hosts, discovering);
  async function act(key: string, action: (signal: AbortSignal) => Promise<string | null>) {
    const signal = latest.next();
    setBusy(key); setProblem(null);
    try { const shown = await action(signal); if (!signal.aborted) setProblem(shown); }
    catch (cause) { if (!signal.aborted) setProblem(toError(cause).message); }
    finally { if (!signal.aborted) setBusy(null); }
  }
  const add = (host: string) => { void act(`add:${host}`, async signal => {
    const shown = addProblemText(await machines.add(host, signal));
    if (!shown && !signal.aborted && host === name.trim()) setName('');
    return shown;
  }); };
  const remove = (host: string) => { void act(`remove:${host}`, async signal => { await machines.remove(host, signal); return null; }); };
  return <OutboundView hosts={machines.list} probes={machines.probes} found={found} discovering={discovering} name={name} busy={busy} problem={problem}
    onName={setName} onAdd={add} onRemove={remove} />;
}

export function RemoteSettings({ gateway, machines }: { gateway: RemoteGateway; machines: Machines }) {
  const { state, apply, retry } = useRemoteAccess(gateway);
  const now = useClock(60_000);
  const running = state.phase === 'ready' && state.value.state === 'running';
  return <div className="remote-access">
    <section className="settings-section" aria-labelledby="remote-inbound">
      <h2 id="remote-inbound">{labels.remoteInbound}</h2>
      <RemoteAccessView state={state} now={now} onApply={apply} onRetry={retry} />
    </section>
    <section className="settings-section" aria-labelledby="remote-outbound">
      <h2 id="remote-outbound">{labels.remoteOutbound}</h2>
      <Outbound machines={machines} discovering={running} />
    </section>
  </div>;
}
