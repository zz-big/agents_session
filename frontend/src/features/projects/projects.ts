import type { AgentName } from '../../domain/agent.ts';
import type { ProjectSelection } from '../../domain/project.ts';

export interface ProjectGateway {
  agents(signal: AbortSignal): Promise<readonly AgentName[]>;
  projects(signal: AbortSignal): Promise<ProjectSelection>;
  selectProjects(paths: readonly string[], signal: AbortSignal): Promise<ProjectSelection>;
  chooseFolder(signal: AbortSignal): Promise<string | null>;
}

export type ProjectEdit = (selected: readonly string[]) => readonly string[] | null;
type Select = (paths: readonly string[], signal: AbortSignal) => Promise<ProjectSelection>;

export class ProjectEdits {
  readonly #select: Select;
  readonly #confirmed: (selection: ProjectSelection) => void;
  #selected: readonly string[] | null = null;
  #queue: Promise<void> = Promise.resolve();

  constructor(select: Select, confirmed: (selection: ProjectSelection) => void) {
    this.#select = select;
    this.#confirmed = confirmed;
  }

  known(selected: readonly string[] | null): void { this.#selected = selected; }

  apply(edit: ProjectEdit, signal: AbortSignal): Promise<void> {
    const run = this.#queue.then(async () => {
      const next = this.#selected && !signal.aborted ? edit(this.#selected) : null;
      if (!next) return;
      const selection = await this.#select(next, signal);
      this.#selected = selection.selected;
      this.#confirmed(selection);
    });
    this.#queue = run.catch(() => undefined);
    return run;
  }
}
