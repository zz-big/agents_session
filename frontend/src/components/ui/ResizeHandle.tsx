import { useRef, type CSSProperties, type KeyboardEvent } from 'react';

export type PaneWidth = {
  width: number;
  min: number;
  max: number;
  resize: (width: number) => void;
  commit: () => void;
  reset: () => void;
};

export type HandleEdge = 'start' | 'end';

const keyStep = 16;
const wideKeyStep = 64;

export function widthVariable(name: `--${string}`, pane: PaneWidth): CSSProperties {
  return { [name]: `${pane.width}px` } as CSSProperties;
}

function shownWidth(handle: HTMLElement, fallback: number): number {
  const width = handle.parentElement?.getBoundingClientRect().width ?? 0;
  return width > 0 ? Math.round(width) : fallback;
}

export function ResizeHandle({ pane, edge, label }: { pane: PaneWidth; edge: HandleEdge; label: string }) {
  const drag = useRef<{ x: number; width: number } | null>(null);
  const growth = edge === 'end' ? 1 : -1;
  const set = (width: number) => { pane.resize(width); pane.commit(); };
  const finish = () => {
    if (!drag.current) return;
    drag.current = null;
    pane.commit();
  };
  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    const step = (event.shiftKey ? wideKeyStep : keyStep) * growth;
    const leftmost = growth > 0 ? pane.min : pane.max, rightmost = growth > 0 ? pane.max : pane.min;
    switch (event.key) {
      case 'ArrowLeft': set(shownWidth(event.currentTarget, pane.width) - step); break;
      case 'ArrowRight': set(shownWidth(event.currentTarget, pane.width) + step); break;
      case 'Home': set(leftmost); break;
      case 'End': set(rightmost); break;
      default: return;
    }
    event.preventDefault();
  };
  return <div className={`resize-handle resize-${edge}`} role="separator" aria-orientation="vertical" aria-label={label} tabIndex={0}
    aria-valuenow={pane.width} aria-valuemin={pane.min} aria-valuemax={pane.max}
    onPointerDown={event => {
      if (event.button !== 0) return;
      event.preventDefault();
      event.currentTarget.setPointerCapture?.(event.pointerId);
      drag.current = { x: event.clientX, width: shownWidth(event.currentTarget, pane.width) };
    }}
    onPointerMove={event => { if (drag.current) pane.resize(drag.current.width + growth * (event.clientX - drag.current.x)); }}
    onPointerUp={finish} onLostPointerCapture={finish}
    onDoubleClick={pane.reset} onKeyDown={onKeyDown} />;
}
