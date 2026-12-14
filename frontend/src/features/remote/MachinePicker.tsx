import './machines.css';
import { useEffect, useRef, useState } from 'react';
import { Icon } from '../../components/ui/Icon.tsx';
import { labels } from '../../lib/i18n.ts';
import type { Probe } from './machines.ts';
import type { Machines } from './useMachines.ts';

function probeLabel(probe: Probe | undefined): string {
  if (probe === undefined || probe === 'checking') return labels.machineChecking;
  return probe.online ? '' : labels.machineOffline;
}

export function MachinePicker({ machines, machine, onChoose, onManage }: { machines: Machines; machine: string; onChoose: (machine: string) => void; onManage: () => void }) {
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const outside = (event: PointerEvent) => { if (!root.current?.contains(event.target as Node)) setOpen(false); };
    const escape = (event: KeyboardEvent) => { if (event.key === 'Escape') { event.preventDefault(); setOpen(false); } };
    window.addEventListener('pointerdown', outside);
    window.addEventListener('keydown', escape);
    return () => { window.removeEventListener('pointerdown', outside); window.removeEventListener('keydown', escape); };
  }, [open]);
  const toggle = () => { if (!open) void machines.refresh(); setOpen(!open); };
  const choose = (next: string) => { setOpen(false); onChoose(next); };
  const hosts = machines.list.phase === 'ready' ? machines.list.value : [];
  return <div className="machine-picker" ref={root}>
    <button className="machine-trigger" aria-haspopup="menu" aria-expanded={open} title={labels.switchMachine} onClick={toggle}>
      <Icon name="laptop" /><span>{machine === '' ? labels.thisMachine : machine}</span><Icon name="chevron" />
    </button>
    {open && <div className="machine-menu" role="menu" aria-label={labels.switchMachine}>
      <button role="menuitemradio" aria-checked={machine === ''} onClick={() => choose('')}>
        <span className="machine-dot machine-dot-on" aria-hidden="true" /><span className="machine-name">{labels.thisMachine}</span>
      </button>
      {hosts.map(host => {
        const probe = machines.probes.get(host), online = probe !== undefined && probe !== 'checking' && probe.online;
        return <button key={host} role="menuitemradio" aria-checked={machine === host} className={online ? undefined : 'machine-away'}
          title={probe !== undefined && probe !== 'checking' ? probe.error || undefined : undefined} onClick={() => choose(host)}>
          <span className={online ? 'machine-dot machine-dot-on' : 'machine-dot'} aria-hidden="true" />
          <span className="machine-name">{host}</span><small>{probeLabel(probe)}</small>
        </button>;
      })}
      {machines.list.phase === 'failed' && <p className="machine-menu-note" role="alert">{machines.list.error.message}</p>}
      <hr />
      <button role="menuitem" onClick={() => { setOpen(false); onManage(); }}><Icon name="settings" /><span className="machine-name">{labels.manageMachines}</span></button>
    </div>}
  </div>;
}
