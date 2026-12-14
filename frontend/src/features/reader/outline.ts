import type { OutlineTurn } from '../../domain/history.ts';
import type { SessionIdentity } from '../../domain/session.ts';

export type OutlineLoader = (session: SessionIdentity, signal: AbortSignal) => Promise<readonly OutlineTurn[]>;
