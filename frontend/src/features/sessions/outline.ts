import type { PageLoader, SessionIdentity } from './history.ts';

export type OutlineTurn = Readonly<{ seq: number; prompt: string }>;
const promptLength = 80;

export async function readOutline(session: SessionIdentity, loadPage: PageLoader, signal: AbortSignal, onPage: (turns: readonly OutlineTurn[]) => void): Promise<void> {
  const turns = new Map<number, string>();
  const seen = new Set<string>();
  let cursor = '';
  do {
    const page = await loadPage({ session, fromTurn: 0, kind: 'user_message', cursor }, signal);
    signal.throwIfAborted();
    for (const item of page.items) {
      if (item.kind !== 'user_message') throw new Error('outline: unexpected item kind');
      if (!turns.has(item.turnSeq)) turns.set(item.turnSeq, (item.text ?? '').replace(/\s+/g, ' ').trim().slice(0, promptLength));
    }
    if (page.next && (page.next === cursor || seen.has(page.next))) throw new Error('outline: repeated cursor');
    seen.add(page.next);
    cursor = page.next;
    onPage(Object.freeze([...turns].sort(([a], [b]) => a - b).map(([seq, prompt]) => Object.freeze({ seq, prompt }))));
  } while (cursor);
}
