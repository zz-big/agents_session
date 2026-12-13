export type Project = Readonly<{ cwd: string; agents: readonly string[]; available: boolean }>;
export type ProjectIssue = Readonly<{ agent: string; path: string; message: string }>;
export type ProjectSnapshot = Readonly<{ projects: readonly Project[]; selected: readonly string[]; issues: readonly ProjectIssue[] }>;
export interface ProjectGateway {
  projects(signal: AbortSignal): Promise<ProjectSnapshot>;
  selectProjects(paths: readonly string[], signal: AbortSignal): Promise<ProjectSnapshot>;
  chooseFolder(signal: AbortSignal): Promise<string | null>;
}
export function folderName(path: string): string {
  return path.split('/').filter(Boolean).at(-1) ?? path;
}
