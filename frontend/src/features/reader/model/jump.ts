import type { FollowTarget } from './follow.ts';

export const edgeDistance = 2400;

export type HeldTimeline<T> = Readonly<{ waiting: boolean; timeline: readonly T[] }>;

export function holdTimeline<T extends { readonly seq: number }>(
  held: readonly T[] | null,
  loaded: Readonly<{ anchor: number | null | undefined; turns: readonly T[] }>,
  start: number | null,
  followed: FollowTarget,
): HeldTimeline<T> {
  if (held === null) return { waiting: false, timeline: loaded.turns };
  const target = followed?.kind === 'turn' ? followed.seq : held[0]?.seq;
  const waiting = loaded.anchor !== start || !loaded.turns.some(turn => turn.seq === target);
  return { waiting, timeline: waiting ? held : loaded.turns };
}

export type EdgeState = Readonly<{
  busy: boolean;
  hasOlder: boolean;
  hasNewer: boolean;
  waiting: boolean;
  followingBottom: boolean;
  above: number;
  below: number;
}>;

export function edgeToLoad(state: EdgeState): 'older' | 'newer' | null {
  if (state.busy) return null;
  if (state.hasNewer && (state.waiting || state.followingBottom || state.below < edgeDistance)) return 'newer';
  if (!state.waiting && state.hasOlder && state.above < edgeDistance) return 'older';
  return null;
}
