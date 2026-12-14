import './remote.css';
import type { ReactNode } from 'react';
import { Icon } from '../../components/ui/Icon.tsx';
import type { DeviceStatus, RemoteAccess, RemoteDevice } from '../../domain/remote.ts';
import { useClock } from '../../lib/clock.ts';
import { useClipboard } from '../../lib/clipboard.ts';
import { relativeTime } from '../../lib/format.ts';
import { labels } from '../../lib/i18n.ts';
import { actionKey, type RemoteAction, type RemoteGateway } from './remote.ts';
import { useRemoteAccess, type RemoteAccessState } from './useRemoteAccess.ts';

function CopyCommand({ command }: { command: string }) {
  const { state, copy } = useClipboard();
  const label = state === 'copied' ? labels.copied : state === 'failed' ? labels.copyFailed : labels.copy;
  return <div className="remote-command">
    <code>{command}</code>
    <button className="remote-copy" onClick={() => copy(command)} aria-label={label} title={label} aria-live="polite">
      <Icon name={state === 'copied' ? 'check' : 'copy'} />
    </button>
  </div>;
}

type Button = (action: RemoteAction, label: string, primary?: boolean) => ReactNode;

type Status = Readonly<{ title: string; detail: string; tone: 'muted' | 'on' | 'alert' }>;

function statusOf(access: RemoteAccess): Status {
  if (access.stalled) return { title: labels.remoteStarting, detail: labels.remoteStalled, tone: 'alert' };
  switch (access.state) {
    case 'off': return { title: labels.remoteStateOff, detail: labels.remoteAccessHint, tone: 'muted' };
    case 'starting': return { title: labels.remoteStarting, detail: '', tone: 'muted' };
    case 'login': return access.loginUrl ? { title: labels.remoteStateLogin, detail: labels.remoteLoginHint, tone: 'muted' } : { title: labels.remoteStarting, detail: '', tone: 'muted' };
    case 'running': return { title: labels.remoteStateRunning, detail: access.address, tone: 'on' };
    case 'failed': return { title: labels.remoteStateFailed, detail: access.error, tone: 'alert' };
  }
}

function mainAction(access: RemoteAccess, button: Button): ReactNode {
  if (access.state === 'off') return button({ kind: 'enable' }, labels.remoteTurnOn, true);
  const off = button({ kind: 'disable' }, labels.remoteTurnOff);
  if (access.state === 'login' && access.loginUrl) return <span className="remote-actions">{button({ kind: 'login' }, labels.remoteSignIn, true)}{off}</span>;
  return off;
}

function deviceActions(d: RemoteDevice, button: Button): ReactNode {
  const allow = { kind: 'allow', id: d.id } as const, block = { kind: 'block', id: d.id } as const;
  switch (d.status) {
    case 'waiting': return <>{button(allow, labels.remoteAllow, true)}{button(block, labels.remoteBlock)}</>;
    case 'blocked': return button(allow, labels.remoteAllow);
    default: return button(block, labels.remoteBlock);
  }
}

const badge: Partial<Record<DeviceStatus, string>> = { waiting: labels.remoteStatusWaiting, blocked: labels.remoteStatusBlocked };
const waitingFirst = (devices: readonly RemoteDevice[]) => [...devices].sort((a, b) => Number(b.status === 'waiting') - Number(a.status === 'waiting'));

function Devices({ devices, now, button }: { devices: readonly RemoteDevice[]; now: number; button: Button }) {
  return <section className="settings-section">
    <h2>{labels.remoteDevices}</h2>
    {devices.length === 0 ? <p className="muted">{labels.remoteNoDevices}</p> : <ul className="list-card">
      {waitingFirst(devices).map(d => <li key={d.id} className={`list-row remote-device remote-device-${d.status}`}>
        <Icon name="laptop" />
        <span className="list-text">
          <span>{d.name}{badge[d.status] && <span className={`remote-badge remote-badge-${d.status}`}>{badge[d.status]}</span>}</span>
          <small>{d.status === 'own' ? labels.remoteStatusOwn : d.user} · <time dateTime={d.lastSeen}>{relativeTime(d.lastSeen, now)}</time></small>
        </span>
        <span className="remote-actions">{deviceActions(d, button)}</span>
      </li>)}
    </ul>}
  </section>;
}

export function RemoteAccessView({ state, now, onApply, onRetry }: { state: RemoteAccessState; now: number; onApply: (action: RemoteAction) => void; onRetry: () => void }) {
  if (state.phase === 'loading') return <p className="muted" role="status">{labels.loading}</p>;
  if (state.phase === 'failed') return <p role="alert">{state.error.message} <button onClick={onRetry}>{labels.retry}</button></p>;
  const access = state.value, status = statusOf(access);
  const button: Button = (action, label, primary = false) =>
    <button key={actionKey(action)} className={primary ? 'row-button row-button-primary' : 'row-button'} disabled={state.busy !== null} aria-busy={state.busy === actionKey(action)} onClick={() => onApply(action)}>{label}</button>;
  return <div className="remote-access">
    {state.error && <p className="remote-alert" role="alert">{state.error.message}</p>}
    <ul className="list-card">
      <li className="list-row remote-status">
        <span className={`remote-dot remote-dot-${status.tone}`} aria-hidden="true" />
        <span className="list-text" role={status.tone === 'alert' ? 'alert' : 'status'}>
          <span>{status.title}</span>
          {status.detail && <small className={status.tone === 'alert' ? 'remote-alert' : undefined}>{status.detail}</small>}
        </span>
        {mainAction(access, button)}
      </li>
    </ul>
    {access.state === 'running' && <section className="settings-section">
      <h2>{labels.remoteConnect}</h2>
      {access.command && <CopyCommand command={access.command} />}
      <p className="muted">{labels.remoteConnectHint}</p>
    </section>}
    {(access.state !== 'off' || access.devices.length > 0) && <Devices devices={access.devices} now={now} button={button} />}
    {(access.state === 'running' || access.state === 'failed') && <p><button className="link-button" disabled={state.busy !== null} aria-busy={state.busy === 'forget'} onClick={() => onApply({ kind: 'forget' })}>{labels.remoteForget}</button></p>}
  </div>;
}

export function RemoteAccessSettings({ gateway }: { gateway: RemoteGateway }) {
  const { state, apply, retry } = useRemoteAccess(gateway);
  const now = useClock(60_000);
  return <RemoteAccessView state={state} now={now} onApply={apply} onRetry={retry} />;
}
