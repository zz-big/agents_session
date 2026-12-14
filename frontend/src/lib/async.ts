import { useCallback, useEffect, useMemo, useRef, useState, type DependencyList } from 'react';
import { toError } from './errors.ts';

export type Phase<T> =
  | Readonly<{ phase: 'loading' }>
  | Readonly<{ phase: 'ready'; value: T }>
  | Readonly<{ phase: 'failed'; error: Error }>;

export function useAsync<T>(load: (signal: AbortSignal) => Promise<T>, deps: DependencyList, refreshMs: number | null = null): Phase<T> {
  const [state, setState] = useState<Phase<T>>({ phase: 'loading' });
  useEffect(() => {
    const controller = new AbortController();
    const run = () => load(controller.signal).then(
      value => { if (!controller.signal.aborted) setState({ phase: 'ready', value }); },
      cause => { if (!controller.signal.aborted) setState({ phase: 'failed', error: toError(cause) }); });
    setState({ phase: 'loading' });
    void run();
    const timer = refreshMs === null ? undefined : setInterval(() => { void run(); }, refreshMs);
    return () => { controller.abort(); clearInterval(timer); };
  }, [...deps, refreshMs]);
  return state;
}

export type ActionState<T> =
  | Readonly<{ phase: 'loading' }>
  | Readonly<{ phase: 'ready'; value: T; busy: string | null; error: Error | null }>
  | Readonly<{ phase: 'failed'; error: Error }>;

export function useActionResource<T, A>(
  load: (signal: AbortSignal) => Promise<T>,
  run: (action: A, value: T, signal: AbortSignal) => Promise<T>,
  key: (action: A) => string,
  deps: DependencyList,
) {
  const [state, setState] = useState<ActionState<T>>({ phase: 'loading' });
  async function reload(signal: AbortSignal) {
    setState({ phase: 'loading' });
    try {
      const value = await load(signal);
      if (!signal.aborted) setState({ phase: 'ready', value, busy: null, error: null });
    } catch (cause) { if (!signal.aborted) setState({ phase: 'failed', error: toError(cause) }); }
  }
  const lifetime = useLifetimeSignal(signal => { void reload(signal); }, deps);
  async function apply(action: A) {
    if (state.phase !== 'ready' || state.busy) return;
    const signal = lifetime(), before = state.value;
    setState({ phase: 'ready', value: before, busy: key(action), error: null });
    try {
      const value = await run(action, before, signal);
      if (!signal.aborted) setState({ phase: 'ready', value, busy: null, error: null });
    } catch (cause) { if (!signal.aborted) setState({ phase: 'ready', value: before, busy: null, error: toError(cause) }); }
  }
  return { state, setState, lifetime, apply: (action: A) => { void apply(action); }, retry: () => { void reload(lifetime()); } };
}

export function useLatestSignal() {
  const current = useRef<AbortController | null>(null);
  useEffect(() => () => current.current?.abort(), []);
  return useMemo(() => ({
    next(): AbortSignal {
      current.current?.abort();
      const controller = new AbortController();
      current.current = controller;
      return controller.signal;
    },
    cancel() { current.current?.abort(); },
  }), []);
}

export function useLifetimeSignal(start: (signal: AbortSignal) => void, deps: DependencyList): () => AbortSignal {
  const current = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    current.current = controller;
    start(controller.signal);
    return () => controller.abort();
  }, deps);
  return useCallback(() => (current.current ??= new AbortController()).signal, []);
}
