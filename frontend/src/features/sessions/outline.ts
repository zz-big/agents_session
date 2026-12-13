import type { SessionIdentity } from './history.ts';

export type OutlineTurn = Readonly<{ seq: number; prompt: string }>;
export type OutlineLoader = (session: SessionIdentity, signal: AbortSignal) => Promise<readonly OutlineTurn[]>;
