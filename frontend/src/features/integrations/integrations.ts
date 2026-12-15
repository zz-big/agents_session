import type { CaptureProblem } from '../../domain/capture.ts';
import type { Integrations } from '../../domain/integration.ts';

export interface IntegrationGateway {
  captureProblems(signal: AbortSignal): Promise<readonly CaptureProblem[]>;
  integrations(signal: AbortSignal): Promise<Integrations>;
  installSkill(agent: string, signal: AbortSignal): Promise<Integrations>;
  removeSkill(agent: string, signal: AbortSignal): Promise<Integrations>;
}

export type IntegrationAction = Readonly<{ kind: 'installSkill' | 'removeSkill'; agent: string }>;

export function actionKey(action: IntegrationAction): string {
  return `${action.kind}:${action.agent}`;
}

export function run(gateway: IntegrationGateway, action: IntegrationAction, signal: AbortSignal): Promise<Integrations> {
  switch (action.kind) {
    case 'installSkill': return gateway.installSkill(action.agent, signal);
    case 'removeSkill': return gateway.removeSkill(action.agent, signal);
  }
}
