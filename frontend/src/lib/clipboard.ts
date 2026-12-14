import { useCallback, useState } from 'react';

export type CopyState = 'idle' | 'copied' | 'failed';

export function useClipboard() {
  const [state, setState] = useState<CopyState>('idle');
  const write = useCallback(async (text: string) => {
    try { await navigator.clipboard.writeText(text); setState('copied'); }
    catch (cause) { setState('failed'); throw cause; }
  }, []);
  const copy = useCallback((text: string) => { write(text).catch(() => undefined); }, [write]);
  return { state, write, copy };
}
