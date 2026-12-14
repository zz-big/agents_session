import type { AgentName } from '../../domain/agent.ts';
import type { ProjectSelection } from '../../domain/project.ts';

export interface ProjectGateway {
  agents(signal: AbortSignal): Promise<readonly AgentName[]>;
  projects(signal: AbortSignal): Promise<ProjectSelection>;
  selectProjects(paths: readonly string[], signal: AbortSignal): Promise<ProjectSelection>;
  chooseFolder(signal: AbortSignal): Promise<string | null>;
}
