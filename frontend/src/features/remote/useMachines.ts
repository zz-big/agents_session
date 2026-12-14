import { useState } from 'react';
import type { MachineProblem } from '../../domain/remote.ts';
import type { Phase } from '../../lib/async.ts';
import { useLifetimeSignal } from '../../lib/async.ts';
import { toError } from '../../lib/errors.ts';
import type { MachineGateway, Probe } from './machines.ts';

export type Machines = ReturnType<typeof useMachines>;

export function useMachines(gateway: MachineGateway) {
  const [list, setList] = useState<Phase<readonly string[]>>({ phase: 'loading' });
  const [probes, setProbes] = useState<ReadonlyMap<string, Probe>>(new Map());
  async function load(signal: AbortSignal): Promise<readonly string[] | null> {
    try {
      const value = await gateway.machines(signal);
      if (!signal.aborted) setList({ phase: 'ready', value });
      return value;
    } catch (cause) {
      if (!signal.aborted) setList({ phase: 'failed', error: toError(cause) });
      return null;
    }
  }
  const lifetime = useLifetimeSignal(signal => { void load(signal); }, [gateway]);
  function probe(host: string, signal: AbortSignal) {
    setProbes(current => new Map(current).set(host, 'checking'));
    gateway.probeMachine(host, signal).then(
      result => { if (!signal.aborted) setProbes(current => new Map(current).set(host, result)); },
      cause => { if (!signal.aborted) setProbes(current => new Map(current).set(host, { online: false, sessions: 0, problem: '', error: toError(cause).message })); });
  }
  return {
    list, probes,
    async refresh() {
      const signal = lifetime(), hosts = await load(signal);
      for (const host of hosts ?? []) probe(host, signal);
    },
    async add(host: string, signal: AbortSignal): Promise<MachineProblem> {
      const added = await gateway.addMachine(host, signal);
      if (!signal.aborted && added.problem === '') { setList({ phase: 'ready', value: added.machines }); probe(host, lifetime()); }
      return added.problem;
    },
    async remove(host: string, signal: AbortSignal) {
      const value = await gateway.removeMachine(host, signal);
      if (!signal.aborted) setList({ phase: 'ready', value });
    },
    discover: gateway.discoverMachines,
  };
}
