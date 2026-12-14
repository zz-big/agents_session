import { useCallback, useEffect, useMemo, useRef, useState, type DependencyList } from 'react';
import { toError } from './errors.ts';

export type Phase<T> =
  | Readonly<{ phase: 'loading' }>
  | Readonly<{ phase: 'ready'; value: T }>
  | Readonly<{ phase: 'failed'; error: Error }>;

export function useAsync<T>(load: (signal: AbortSignal) => Promise<T>, deps: DependencyList): Phase<T> {
  const [state, setState] = useState<Phase<T>>({ phase: 'loading' });
  useEffect(() => {
    const controller = new AbortController();
    setState({ phase: 'loading' });
    load(controller.signal).then(
      value => { if (!controller.signal.aborted) setState({ phase: 'ready', value }); },
      cause => { if (!controller.signal.aborted) setState({ phase: 'failed', error: toError(cause) }); });
    return () => controller.abort();
  }, deps);
  return state;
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
