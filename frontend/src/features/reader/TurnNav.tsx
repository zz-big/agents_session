import { useEffect, useRef, useState, type RefObject } from 'react';
import type { OutlineTurn } from '../../domain/history.ts';
import { labels } from '../../lib/i18n.ts';

type Peek = Readonly<{ seq: number; top: number; text: string }>;

export function TurnNav({ turns, active, frame, scroller, onJump }: {
  turns: readonly OutlineTurn[];
  active: number;
  frame: RefObject<HTMLElement | null>;
  scroller: RefObject<HTMLElement | null>;
  onJump: (seq: number) => void;
}) {
  const nav = useRef<HTMLElement>(null);
  const [peek, setPeek] = useState<Peek | null>(null);
  useEffect(() => {
    const list = nav.current, mark = list?.querySelector<HTMLElement>('[aria-current]');
    if (!list || !mark) return;
    list.scrollTop = mark.offsetTop + mark.offsetHeight / 2 - list.clientHeight / 2;
  }, [active]);
  useEffect(() => {
    const element = scroller.current;
    if (!element) return;
    const hide = () => setPeek(null);
    element.addEventListener('scroll', hide, { passive: true });
    return () => element.removeEventListener('scroll', hide);
  }, [scroller]);
  if (turns.length <= 1) return null;
  return <>
    <nav className="turn-nav" ref={nav} aria-label={labels.turnOutline} onScroll={() => setPeek(null)}>
      {turns.map(turn => {
        const show = (event: { currentTarget: HTMLElement }) => {
          const box = frame.current?.getBoundingClientRect(), rect = event.currentTarget.getBoundingClientRect();
          if (box) setPeek({ seq: turn.seq, top: rect.top + rect.height / 2 - box.top, text: turn.prompt });
        };
        return <button key={turn.seq} aria-current={active === turn.seq ? 'location' : undefined} aria-label={`${turn.seq + 1} ${turn.prompt}`}
          onMouseEnter={show} onFocus={show} onMouseLeave={() => setPeek(null)} onBlur={() => setPeek(null)} onClick={() => onJump(turn.seq)}>
          <span className="turn-bar" />
        </button>;
      })}
    </nav>
    {peek && <div className="turn-peek" style={{ top: peek.top }} aria-hidden="true"><b>{peek.seq + 1}</b>{peek.text}</div>}
  </>;
}
