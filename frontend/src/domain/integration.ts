export const integrationStates = ['absent', 'installed', 'outdated', 'foreign', 'unsupported'] as const;
export type IntegrationState = typeof integrationStates[number];
type CommandIntegration = Readonly<{ state: IntegrationState; path: string }>;
type SkillIntegration = Readonly<{ agent: string; displayName: string; state: IntegrationState; path: string }>;
export type Integrations = Readonly<{ command: CommandIntegration; skills: readonly SkillIntegration[] }>;
