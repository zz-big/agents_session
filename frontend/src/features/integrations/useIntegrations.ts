import { useState } from 'react';
import type { Integrations } from '../../domain/integration.ts';
import { useLifetimeSignal } from '../../lib/async.ts';
import { toError } from '../../lib/errors.ts';
import { actionKey, run, type IntegrationAction, type IntegrationGateway } from './integrations.ts';

export type IntegrationsState =
  | Readonly<{ phase: 'loading' }>
  | Readonly<{ phase: 'ready'; value: Integrations; busy: string | null; error: Error | null }>
  | Readonly<{ phase: 'failed'; error: Error }>;

export function useIntegrations(gateway: IntegrationGateway) {
  const [state, setState] = useState<IntegrationsState>({ phase: 'loading' });
  async function load(signal: AbortSignal) {
    setState({ phase: 'loading' });
    try {
      const value = await gateway.integrations(signal);
      if (!signal.aborted) setState({ phase: 'ready', value, busy: null, error: null });
    } catch (cause) { if (!signal.aborted) setState({ phase: 'failed', error: toError(cause) }); }
  }
  const lifetime = useLifetimeSignal(signal => { void load(signal); }, [gateway]);
  async function apply(action: IntegrationAction) {
    if (state.phase !== 'ready' || state.busy) return;
    const signal = lifetime(), before = state.value;
    setState({ phase: 'ready', value: before, busy: actionKey(action), error: null });
    try {
      const value = await run(gateway, action, signal);
      if (!signal.aborted) setState({ phase: 'ready', value, busy: null, error: null });
    } catch (cause) { if (!signal.aborted) setState({ phase: 'ready', value: before, busy: null, error: toError(cause) }); }
  }
  return { state, apply: (action: IntegrationAction) => { void apply(action); }, retry: () => { void load(lifetime()); } };
}
