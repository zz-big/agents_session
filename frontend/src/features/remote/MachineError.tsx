import type { ReactNode } from 'react';
import type { MachineProbe } from '../../domain/remote.ts';
import type { ErrorExplainer } from '../../components/ui/ErrorText.tsx';
import { useAsync } from '../../lib/async.ts';
import { format, labels } from '../../lib/i18n.ts';
import { probeText } from './machines.ts';

const reuseProbeMs = 3000;

export function machineErrorExplainer(machine: string, probe: (host: string, signal: AbortSignal) => Promise<MachineProbe>): ErrorExplainer {
  let last: { at: number; result: Promise<MachineProbe> } | null = null;
  const shared = () => {
    const now = Date.now();
    if (last === null || now - last.at > reuseProbeMs) last = { at: now, result: probe(machine, new AbortController().signal) };
    return last.result;
  };
  return function MachineErrorText({ error, fallback, detailed }: { error: Error; fallback: ReactNode; detailed: boolean }) {
    const why = useAsync(() => shared(), [error]);
    if (why.phase === 'ready' && why.value.online) return <>{fallback}</>;
    const reason = why.phase === 'ready' ? probeText(why.value) : why.phase === 'failed' ? labels.machineOffline : labels.machineChecking;
    return <>
      {format(labels.machineUnreachable, { machine, reason })}
      {detailed && <details><summary>{labels.errorDetails}</summary><pre>{error.message}</pre></details>}
    </>;
  };
}
