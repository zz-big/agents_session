import { useEffect } from 'react';
import type { RemoteAccess } from '../../domain/remote.ts';
import { useActionResource, type ActionState } from '../../lib/async.ts';
import { toError } from '../../lib/errors.ts';
import { needsPolling, pollMs, run, type RemoteAction, type RemoteGateway } from './remote.ts';

export type RemoteAccessState = ActionState<RemoteAccess>;

export function useRemoteAccess(gateway: RemoteGateway) {
  const { state, setState, lifetime, apply, retry } = useActionResource<RemoteAccess, RemoteAction>(
    signal => gateway.remoteAccess(signal), (action, before, signal) => run(gateway, action, before, signal), action => action.kind, [gateway]);
  const polling = state.phase === 'ready' && state.busy === null && needsPolling(state.value);
  useEffect(() => {
    if (!polling) return;
    const signal = lifetime();
    const timer = setTimeout(() => {
      gateway.remoteAccess(signal).then(
        value => { if (!signal.aborted) setState(s => s.phase === 'ready' && s.busy === null ? { ...s, value } : s); },
        cause => { if (!signal.aborted) setState(s => s.phase === 'ready' ? { ...s, error: toError(cause) } : s); });
    }, pollMs);
    return () => clearTimeout(timer);
  }, [polling, state]);
  return { state, apply, retry };
}
