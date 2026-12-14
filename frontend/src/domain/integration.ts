export const integrationStates = ['absent', 'installed', 'outdated', 'foreign', 'unsupported'] as const;
export type IntegrationState = typeof integrationStates[number];
export type CommandIntegration = Readonly<{ state: IntegrationState; path: string }>;
export type SkillIntegration = Readonly<{ agent: string; displayName: string; state: IntegrationState; path: string }>;
export type Integrations = Readonly<{ command: CommandIntegration; skills: readonly SkillIntegration[] }>;

export function isIntegrationState(value: unknown): value is IntegrationState {
  return integrationStates.includes(value as IntegrationState);
}
