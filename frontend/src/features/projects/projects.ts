export type Project = Readonly<{ cwd: string; agents: readonly string[]; selected: boolean; available: boolean }>;
export type ProjectIssue = Readonly<{ agent: string; path: string; message: string }>;
export type ProjectSnapshot = Readonly<{ projects: readonly Project[]; selected: readonly string[]; issues: readonly ProjectIssue[] }>;
export interface ProjectGateway {
  projects(signal: AbortSignal): Promise<ProjectSnapshot>;
  selectProjects(paths: readonly string[], signal: AbortSignal): Promise<ProjectSnapshot>;
}
