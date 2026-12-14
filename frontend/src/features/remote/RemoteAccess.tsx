import './remote.css';
import { useEffect, useState, type FormEvent, type ReactNode } from 'react';
import type { DeviceStatus, RemoteAccess, RemoteDevice } from '../../domain/remote.ts';
import { useAsync, useLatestSignal, type Phase } from '../../lib/async.ts';
import { useClock } from '../../lib/clock.ts';
import { toError } from '../../lib/errors.ts';
import { relativeTime } from '../../lib/format.ts';
import { labels } from '../../lib/i18n.ts';
import { AlertText, PhaseStatus, RowButton } from '../../components/ui/Status.tsx';
import { addProblemText, isOnline, probeError, probeText, type Probe } from './machines.ts';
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
const deviceDots: Readonly<Record<DeviceStatus, string>> = { own: 'status-dot-on', allowed: 'status-dot-on', waiting: 'status-dot-waiting', blocked: '' };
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
  if (state.phase !== 'ready') return <PhaseStatus state={state} onRetry={onRetry} />;
  const access = state.value, line = accessLine(access), on = access.state !== 'off';
  const button: Button = (action, label, primary = false) =>
    <RowButton key={actionKey(action)} busy={state.busy} busyKey={actionKey(action)} primary={primary} onClick={() => onApply(action)}>{label}</RowButton>;
  return <>
    <ul className="list-card">
      <li className="list-row">
        <span className="list-text">
          <span id="remote-allow">{labels.remoteAllowAccess}</span>
          {line && <small className={line.alert ? 'alert-text' : undefined} role={line.alert ? 'alert' : 'status'} title={access.error || undefined}>{line.text}</small>}
        </span>
        {access.state === 'login' && access.loginUrl && !access.stalled && button({ kind: 'login' }, labels.remoteSignIn, true)}
        <button className="switch" role="switch" aria-checked={on} aria-labelledby="remote-allow" disabled={state.busy !== null}
          aria-busy={state.busy === 'enable' || state.busy === 'disable'} onClick={() => onApply({ kind: on ? 'disable' : 'enable' })} />
      </li>
      {waitingFirst(access.devices).map(d => <li key={d.id} className={`list-row remote-device remote-device-${d.status}`}>
        <span className={`status-dot ${deviceDots[d.status]}`} aria-hidden="true" />
        <span className="list-text">
          <span>{d.name}</span>
          <small>{deviceLine(d)}<time dateTime={d.lastSeen}>{relativeTime(d.lastSeen, now)}</time></small>
        </span>
        <span className="remote-actions">{deviceActions(d, button)}</span>
      </li>)}
    </ul>
    {state.error && <AlertText>{state.error.message}</AlertText>}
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
    <span className={online ? 'status-dot status-dot-on' : 'status-dot'} aria-hidden="true" />
    <span className="list-text"><span className={online ? undefined : 'muted'}>{host}</span>{sub}</span>
    {action}
  </li>;
  const button = (key: string, label: string, run: () => void, primary = false) =>
    <RowButton busy={busy} busyKey={key} primary={primary} onClick={run}>{label}</RowButton>;
  return <>
    <PhaseStatus state={hosts} />
    {hosts.phase === 'ready' && <ul className="list-card">
      {hosts.value.length === 0 && <li className="list-row"><span className="list-text muted">{labels.noMachines}</span></li>}
      {hosts.value.map(host => {
        const probe = probes.get(host);
        return row(host, <small title={probeError(probe)}>{probeText(probe)}</small>, isOnline(probe),
          button(`remove:${host}`, labels.machineRemove, () => onRemove(host)));
      })}
    </ul>}
    <h3 className="remote-subtitle">{labels.machinesFound}</h3>
    <ul className="list-card">
      {!discovering && <li className="list-row"><span className="list-text muted">{labels.machinesFoundHint}</span></li>}
      {found.phase === 'failed' && <li className="list-row"><span className="list-text alert-text" role="alert">{found.error.message}</span></li>}
      {found.phase === 'ready' && found.value.map(host => row(host, null, true, button(`add:${host}`, labels.machineAdd, () => onAdd(host), true)))}
      <li className="list-row">
        <form className="machine-add" onSubmit={submit}>
          <input value={name} onChange={event => onName(event.target.value)} placeholder={labels.machineNamePlaceholder} aria-label={labels.machineName} spellCheck={false} autoCapitalize="off" autoCorrect="off" />
          <RowButton type="submit" busy={busy} busyKey={`add:${name.trim()}`} disabled={name.trim() === ''}>{labels.machineAdd}</RowButton>
        </form>
      </li>
    </ul>
    {problem && <AlertText>{problem}</AlertText>}
  </>;
}

const discoveryIntervalMs = 10_000;

function Outbound({ machines, discovering }: { machines: Machines; discovering: boolean }) {
  const [name, setName] = useState('');
  const [busy, setBusy] = useState<string | null>(null), [problem, setProblem] = useState<string | null>(null);
  const latest = useLatestSignal();
  useEffect(() => { void machines.refresh(); }, []);
  const hosts = machines.list.phase === 'ready' ? machines.list.value : null;
  const found = useAsync(signal => discovering ? machines.discover(signal) : Promise.resolve([]), [machines.discover, hosts, discovering], discovering ? discoveryIntervalMs : null);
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
