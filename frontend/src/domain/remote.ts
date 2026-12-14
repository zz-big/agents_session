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
  command: string;
  error: string;
  devices: readonly RemoteDevice[];
}>;
export type MachineProbe = Readonly<{ online: boolean; error: string }>;
