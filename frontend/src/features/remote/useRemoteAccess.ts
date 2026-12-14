import { useEffect, useState } from 'react';
import type { RemoteAccess } from '../../domain/remote.ts';
import { useLifetimeSignal } from '../../lib/async.ts';
import { toError } from '../../lib/errors.ts';
import { actionKey, needsPolling, pollMs, run, type RemoteAction, type RemoteGateway } from './remote.ts';

export type RemoteAccessState =
  | Readonly<{ phase: 'loading' }>
  | Readonly<{ phase: 'ready'; value: RemoteAccess; busy: string | null; error: Error | null }>
  | Readonly<{ phase: 'failed'; error: Error }>;

export function useRemoteAccess(gateway: RemoteGateway) {
  const [state, setState] = useState<RemoteAccessState>({ phase: 'loading' });
  async function load(signal: AbortSignal) {
    setState({ phase: 'loading' });
    try {
      const value = await gateway.remoteAccess(signal);
      if (!signal.aborted) setState({ phase: 'ready', value, busy: null, error: null });
    } catch (cause) { if (!signal.aborted) setState({ phase: 'failed', error: toError(cause) }); }
  }
  const lifetime = useLifetimeSignal(signal => { void load(signal); }, [gateway]);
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
  async function apply(action: RemoteAction) {
    if (state.phase !== 'ready' || state.busy) return;
    const signal = lifetime(), before = state.value;
    setState({ phase: 'ready', value: before, busy: actionKey(action), error: null });
    try {
      const value = await run(gateway, action, before, signal);
      if (!signal.aborted) setState({ phase: 'ready', value, busy: null, error: null });
    } catch (cause) { if (!signal.aborted) setState({ phase: 'ready', value: before, busy: null, error: toError(cause) }); }
  }
  return { state, apply: (action: RemoteAction) => { void apply(action); }, retry: () => { void load(lifetime()); } };
}
