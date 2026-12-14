import type { MachineAdd, MachineProbe, MachineProblem } from '../../domain/remote.ts';
import { format, labels } from '../../lib/i18n.ts';

export interface MachineGateway {
  machines(signal: AbortSignal): Promise<readonly string[]>;
  probeMachine(host: string, signal: AbortSignal): Promise<MachineProbe>;
  addMachine(host: string, signal: AbortSignal): Promise<MachineAdd>;
  removeMachine(host: string, signal: AbortSignal): Promise<readonly string[]>;
  discoverMachines(signal: AbortSignal): Promise<readonly string[]>;
}

export type Probe = 'checking' | MachineProbe;

export function knownMachine(hosts: readonly string[] | null, machine: string): string {
  if (machine === '' || hosts === null) return machine;
  return hosts.includes(machine) ? machine : '';
}

export function isOnline(probe: Probe | undefined): boolean {
  return probe !== undefined && probe !== 'checking' && probe.online;
}

export function probeError(probe: Probe | undefined): string | undefined {
  return probe === undefined || probe === 'checking' ? undefined : probe.error || undefined;
}

export function probeText(probe: Probe | undefined): string {
  if (probe === undefined || probe === 'checking') return labels.machineChecking;
  if (probe.online) return format(labels.machineOnline, { sessions: probe.sessions.toLocaleString() });
  if (probe.problem === 'notServing') return labels.machineNotServing;
  if (probe.problem === 'forbidden') return labels.machineForbidden;
  return labels.machineOffline;
}

const addProblems: Readonly<Record<Exclude<MachineProblem, ''>, string>> = {
  invalidName: labels.addInvalidName, notFound: labels.addNotFound, noAnswer: labels.addNoAnswer, notServing: labels.addNotServing, forbidden: labels.addForbidden,
};

export function addProblemText(problem: MachineProblem): string | null {
  return problem === '' ? null : addProblems[problem];
}
