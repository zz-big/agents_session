import { useCallback, useEffect, useState } from 'react';
import type { AgentName } from '../../domain/agent.ts';
import type { ProjectSelection } from '../../domain/project.ts';
import { useAsync, useLifetimeSignal, type Phase } from '../../lib/async.ts';
import { toError } from '../../lib/errors.ts';
import { ProjectEdits, type ProjectEdit, type ProjectGateway } from './projects.ts';

export type ProjectsState =
  | Readonly<{ phase: 'loading' }>
  | Readonly<{ phase: 'ready'; selection: ProjectSelection; agents: readonly AgentName[] }>
  | Readonly<{ phase: 'failed'; error: Error }>;

export function useProjects(gateway: ProjectGateway, report: (cause: unknown) => void) {
  const [state, setState] = useState<ProjectsState>({ phase: 'loading' });
  const [edits] = useState(() => new ProjectEdits((paths, signal) => gateway.selectProjects(paths, signal), selection => {
    setState(previous => ({ phase: 'ready', selection, agents: previous.phase === 'ready' ? previous.agents : [] }));
  }));
  const discover = useCallback(async (signal: AbortSignal) => {
    setState({ phase: 'loading' });
    edits.known(null);
    try {
      const [selection, agents] = await Promise.all([gateway.projects(signal), gateway.agents(signal)]);
      if (signal.aborted) return;
      edits.known(selection.selected);
      setState({ phase: 'ready', selection, agents });
    } catch (cause) { if (!signal.aborted) setState({ phase: 'failed', error: toError(cause) }); }
  }, [gateway, edits]);
  const lifetime = useLifetimeSignal(signal => { void discover(signal); }, [discover]);
  async function change(edit: ProjectEdit) {
    const signal = lifetime();
    try { await edits.apply(edit, signal); } catch (cause) { if (!signal.aborted) report(cause); }
  }
  return {
    state,
    retry() { void discover(lifetime()); },
    async add() {
      const signal = lifetime();
      try {
        const path = await gateway.chooseFolder(signal);
        if (path) await change(current => current.includes(path) ? null : [...current, path]);
      } catch (cause) { if (!signal.aborted) report(cause); }
    },
    remove(path: string) {
      void change(current => current.includes(path) ? current.filter(candidate => candidate !== path) : null);
    },
  };
}

export const machineRetryMs = 5000;

export function useMachineProjects(load: ((signal: AbortSignal) => Promise<ProjectSelection>) | null, retryMs = machineRetryMs): { state: Phase<ProjectSelection> | null; retry: () => void } {
  const [attempt, setAttempt] = useState(0);
  const state = useAsync(signal => load ? load(signal) : Promise.resolve({ selected: [] }), [load, attempt]);
  const failed = load !== null && state.phase === 'failed';
  useEffect(() => {
    if (!failed) return;
    const timer = setTimeout(() => setAttempt(n => n + 1), retryMs);
    return () => clearTimeout(timer);
  }, [failed, attempt, retryMs]);
  return { state: load ? state : null, retry: () => setAttempt(n => n + 1) };
}
