import type { MachineProbe } from '../../domain/remote.ts';

export interface MachineGateway {
  machines(signal: AbortSignal): Promise<readonly string[]>;
  probeMachine(host: string, signal: AbortSignal): Promise<MachineProbe>;
  addMachine(host: string, signal: AbortSignal): Promise<readonly string[]>;
  removeMachine(host: string, signal: AbortSignal): Promise<readonly string[]>;
  discoverMachines(signal: AbortSignal): Promise<readonly string[]>;
}

export type Probe = 'checking' | MachineProbe;

export function knownMachine(hosts: readonly string[] | null, machine: string): string {
  if (machine === '' || hosts === null) return machine;
  return hosts.includes(machine) ? machine : '';
}
