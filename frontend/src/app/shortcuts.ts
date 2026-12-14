import { useEffect, useRef } from 'react';

export function useCommandKey(key: string, action: () => void): void {
  const latest = useRef(action); latest.current = action;
  useEffect(() => {
    const keydown = (event: KeyboardEvent) => {
      if (!event.isComposing && (event.metaKey || event.ctrlKey) && event.key.toLowerCase() === key) { event.preventDefault(); latest.current(); }
    };
    window.addEventListener('keydown', keydown);
    return () => window.removeEventListener('keydown', keydown);
  }, [key]);
}
