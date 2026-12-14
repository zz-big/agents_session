import { toError } from '../lib/errors.ts';

export type Notice = Readonly<{ id: number; message: string }>;

export function createNotices(limit = 4) {
  let notices: readonly Notice[] = [], next = 1;
  const listeners = new Set<() => void>();
  const emit = () => { for (const listener of listeners) listener(); };
  return {
    snapshot: () => notices,
    subscribe(listener: () => void) { listeners.add(listener); return () => { listeners.delete(listener); }; },
    push(cause: unknown): number {
      const message = toError(cause).message;
      const id = next++;
      notices = Object.freeze([...notices.filter(notice => notice.message !== message), Object.freeze({ id, message })].slice(-limit));
      emit();
      return id;
    },
    dismiss(id: number) {
      if (!notices.some(notice => notice.id === id)) return;
      notices = Object.freeze(notices.filter(notice => notice.id !== id));
      emit();
    },
  };
}
export type Notices = ReturnType<typeof createNotices>;
export const notices = createNotices();
