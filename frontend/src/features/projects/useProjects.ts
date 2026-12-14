import { useCallback, useEffect, useRef, useState } from 'react';
import type { AgentName } from '../../domain/agent.ts';
import type { ProjectSelection } from '../../domain/project.ts';
import { toError } from '../../lib/errors.ts';
import type { ProjectGateway } from './projects.ts';

export type ProjectsState =
  | Readonly<{ phase: 'loading' }>
  | Readonly<{ phase: 'ready'; selection: ProjectSelection; agents: readonly AgentName[] }>
  | Readonly<{ phase: 'failed'; error: Error }>;

export function useProjects(gateway: ProjectGateway, report: (cause: unknown) => void) {
  const [state, setState] = useState<ProjectsState>({ phase: 'loading' });
  const lifetime = useRef(new AbortController());
  const latest = useRef(state); latest.current = state;
  const discover = useCallback(async (signal: AbortSignal) => {
    setState({ phase: 'loading' });
    try {
      const [selection, agents] = await Promise.all([gateway.projects(signal), gateway.agents(signal)]);
      if (!signal.aborted) setState({ phase: 'ready', selection, agents });
    } catch (cause) { if (!signal.aborted) setState({ phase: 'failed', error: toError(cause) }); }
  }, [gateway]);
  useEffect(() => {
    const controller = new AbortController();
    lifetime.current = controller;
    void discover(controller.signal);
    return () => controller.abort();
  }, [discover]);
  async function change(paths: readonly string[]) {
    const signal = lifetime.current.signal;
    try {
      const selection = await gateway.selectProjects(paths, signal);
      setState(previous => ({ phase: 'ready', selection, agents: previous.phase === 'ready' ? previous.agents : [] }));
    } catch (cause) { if (!signal.aborted) report(cause); }
  }
  const selected = () => latest.current.phase === 'ready' ? latest.current.selection.selected : null;
  return {
    state,
    retry() { void discover(lifetime.current.signal); },
    async add() {
      const signal = lifetime.current.signal;
      try {
        const path = await gateway.chooseFolder(signal), current = selected();
        if (path && current && !current.includes(path)) await change([...current, path]);
      } catch (cause) { if (!signal.aborted) report(cause); }
    },
    remove(path: string) {
      const current = selected();
      if (current) void change(current.filter(candidate => candidate !== path));
    },
  };
}
