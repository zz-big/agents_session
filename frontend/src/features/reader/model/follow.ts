export type FollowTarget = { kind: 'bottom' } | { kind: 'turn'; seq: number; offset: number } | null;

export type ScrollBox = {
  scrollTop: number;
  readonly scrollHeight: number;
  readonly clientHeight: number;
  offsetOfTurn(seq: number): number | null;
  firstVisibleTurn(): { seq: number; offset: number } | null;
};

export const turnMargin = 24;
const bottomSlack = 4;

export function createFollow(initial: FollowTarget) {
  let target = initial, written: number | null = null, seen = 0;
  return {
    get target() { return target; },
    set(next: FollowTarget) { target = next; },
    apply(box: ScrollBox): boolean {
      if (!target) return false;
      let top: number;
      if (target.kind === 'bottom') top = box.scrollHeight - box.clientHeight;
      else {
        const offset = box.offsetOfTurn(target.seq);
        if (offset === null) return false;
        top = Math.max(0, offset - target.offset);
      }
      box.scrollTop = top;
      written = seen = box.scrollTop;
      return true;
    },
    observe(box: ScrollBox) {
      const previous = seen;
      seen = box.scrollTop;
      if (written !== null && Math.abs(box.scrollTop - written) < 1) return;
      written = null;
      if (box.scrollTop > previous && box.scrollHeight - box.scrollTop - box.clientHeight <= bottomSlack) { target = { kind: 'bottom' }; return; }
      const visible = box.firstVisibleTurn();
      target = visible ? { kind: 'turn', seq: visible.seq, offset: visible.offset } : null;
    },
  };
}
