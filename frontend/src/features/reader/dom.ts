import { itemKey, type HistoryPosition } from '../../domain/history.ts';

export const turnHeadClass = 'user-message';

export function positionValue(position: HistoryPosition): string {
  return itemKey(position.turnSeq, position.itemSeq);
}
export function itemElement(root: ParentNode, position: HistoryPosition): HTMLElement | null {
  return root.querySelector<HTMLElement>(`[data-position="${positionValue(position)}"]`);
}
export function turnHead(root: ParentNode, seq: number): HTMLElement | null {
  return root.querySelector<HTMLElement>(`.${turnHeadClass}[data-turn="${seq}"]`);
}
export function turnStart(root: ParentNode, seq: number): HTMLElement | null {
  return turnHead(root, seq) ?? root.querySelector<HTMLElement>(`[data-turn="${seq}"]`);
}
export function turnHeads(root: ParentNode): readonly HTMLElement[] {
  return [...root.querySelectorAll<HTMLElement>(`.${turnHeadClass}[data-turn]`)];
}
export function turnElements(root: ParentNode): readonly HTMLElement[] {
  return [...root.querySelectorAll<HTMLElement>('[data-turn]')];
}
export function turnOf(element: HTMLElement): number {
  return Number(element.dataset.turn);
}
