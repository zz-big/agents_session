export const remoteStates = ['off', 'starting', 'login', 'running', 'failed'] as const;
export type RemoteState = typeof remoteStates[number];
export const deviceStatuses = ['own', 'allowed', 'waiting', 'blocked'] as const;
export type DeviceStatus = typeof deviceStatuses[number];
export type RemoteDevice = Readonly<{ id: string; name: string; user: string; lastSeen: string; status: DeviceStatus }>;
export type RemoteAccess = Readonly<{
  state: RemoteState;
  loginUrl: string;
  stalled: boolean;
  address: string;
  error: string;
  devices: readonly RemoteDevice[];
}>;
export const machineProblems = ['', 'invalidName', 'notFound', 'noAnswer', 'notServing', 'forbidden'] as const;
export type MachineProblem = typeof machineProblems[number];
export type MachineProbe = Readonly<{ online: boolean; sessions: number; problem: MachineProblem; error: string }>;
export type MachineAdd = Readonly<{ machines: readonly string[]; problem: MachineProblem }>;
