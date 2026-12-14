import type { Integrations } from '../../domain/integration.ts';
import { useActionResource, type ActionState } from '../../lib/async.ts';
import { actionKey, run, type IntegrationAction, type IntegrationGateway } from './integrations.ts';

export type IntegrationsState = ActionState<Integrations>;

export function useIntegrations(gateway: IntegrationGateway) {
  const { state, apply, retry } = useActionResource<Integrations, IntegrationAction>(
    signal => gateway.integrations(signal), (action, _, signal) => run(gateway, action, signal), actionKey, [gateway]);
  return { state, apply, retry };
}
