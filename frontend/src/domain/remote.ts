export const remoteStates = ['off', 'starting', 'login', 'running', 'failed'] as const;
type RemoteState = typeof remoteStates[number];
export type RemoteAccess = Readonly<{
  state: RemoteState;
  loginUrl: string;
  stalled: boolean;
  address: string;
  error: string;
}>;
export const machineProblems = ['', 'invalidName', 'notFound', 'noAnswer', 'notServing', 'forbidden'] as const;
export type MachineProblem = typeof machineProblems[number];
export type MachineProbe = Readonly<{ online: boolean; sessions: number; problem: MachineProblem; error: string }>;
export type MachineAdd = Readonly<{ machines: readonly string[]; problem: MachineProblem }>;
