export type ProjectSelection = Readonly<{ selected: readonly string[] }>;
export interface ProjectGateway {
  projects(signal: AbortSignal): Promise<ProjectSelection>;
  selectProjects(paths: readonly string[], signal: AbortSignal): Promise<ProjectSelection>;
  chooseFolder(signal: AbortSignal): Promise<string | null>;
}
export function folderName(path: string): string {
  return path.split('/').filter(Boolean).at(-1) ?? path;
}
