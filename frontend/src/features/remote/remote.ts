import type { RemoteAccess } from '../../domain/remote.ts';

export interface RemoteGateway {
  remoteAccess(signal: AbortSignal): Promise<RemoteAccess>;
  setRemoteAccess(on: boolean, signal: AbortSignal): Promise<RemoteAccess>;
  forgetRemoteAccess(signal: AbortSignal): Promise<RemoteAccess>;
  openRemoteLogin(signal: AbortSignal): Promise<void>;
}

export type RemoteAction = Readonly<{ kind: 'enable' | 'disable' | 'forget' | 'login' }>;

export async function run(gateway: RemoteGateway, action: RemoteAction, current: RemoteAccess, signal: AbortSignal): Promise<RemoteAccess> {
  switch (action.kind) {
    case 'enable': return gateway.setRemoteAccess(true, signal);
    case 'disable': return gateway.setRemoteAccess(false, signal);
    case 'forget': return gateway.forgetRemoteAccess(signal);
    case 'login': await gateway.openRemoteLogin(signal); return current;
  }
}

export const pollMs = 3000;

export function needsPolling(access: RemoteAccess): boolean {
  return access.state !== 'off' && access.state !== 'failed';
}
