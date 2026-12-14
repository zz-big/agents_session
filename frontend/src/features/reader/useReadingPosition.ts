import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import type { HistoryLocation } from '../../domain/history.ts';
import type { SessionIdentity } from '../../domain/session.ts';
import { itemElement, turnElements, turnHead, turnHeads, turnOf, turnStart } from './dom.ts';
import { createFollow, turnMargin, type ScrollBox } from './model/follow.ts';
import type { PageLoader } from './model/history.ts';
import { edgeToLoad, holdTimeline } from './model/jump.ts';
import type { TimelineTurn } from './model/timeline.ts';
import { useHistory } from './useHistory.ts';

const turnMarkerReach = 120;
const bottomReach = 4;

function scrollBox(root: HTMLElement): ScrollBox {
  return {
    get scrollTop() { return root.scrollTop; },
    set scrollTop(value: number) { root.scrollTop = value; },
    get scrollHeight() { return root.scrollHeight; },
    get clientHeight() { return root.clientHeight; },
    offsetOfTurn(seq) {
      const element = turnStart(root, seq);
      return element ? root.scrollTop + element.getBoundingClientRect().top - root.getBoundingClientRect().top : null;
    },
    firstVisibleTurn() {
      const top = root.getBoundingClientRect().top;
      for (const element of turnElements(root)) {
        if (element.getBoundingClientRect().bottom > top) {
          const seq = turnOf(element), head = turnHead(root, seq) ?? element;
          return { seq, offset: head.getBoundingClientRect().top - top };
        }
      }
      return null;
    },
  };
}

export function useReadingPosition(session: SessionIdentity, loadPage: PageLoader, target: HistoryLocation | null, process: boolean) {
  const [activeTurn, setActiveTurn] = useState(target?.position?.turnSeq ?? 0);
  const [start, setStart] = useState<number | null>(() => target?.position ? target.position.turnSeq : null);
  const history = useHistory(session, loadPage, start, process);
  const follow = useRef(createFollow(target?.position ? null : { kind: 'bottom' }));
  const pane = useRef<HTMLDivElement>(null);
  const positioned = useRef(false);
  const [held, setHeld] = useState<readonly TimelineTurn[] | null>(null);
  const { waiting, timeline } = holdTimeline(held, history, start, follow.current.target);

  function box(): ScrollBox | null { return pane.current ? scrollBox(pane.current) : null; }
  function scrollTo(element: HTMLElement, behavior: ScrollBehavior = 'auto') {
    const root = pane.current;
    if (root) root.scrollTo({ top: root.scrollTop + element.getBoundingClientRect().top - root.getBoundingClientRect().top - turnMargin, behavior });
  }
  function updateTurnMarker() {
    const root = pane.current;
    if (!root) return;
    const top = root.getBoundingClientRect().top, heads = turnHeads(root);
    let current = start ?? timeline[0]?.seq ?? 0;
    for (const element of heads) if (element.getBoundingClientRect().top <= top + turnMarkerReach) current = turnOf(element);
    if (root.scrollHeight - root.scrollTop - root.clientHeight < bottomReach && heads.length) current = turnOf(heads[heads.length - 1]!);
    setActiveTurn(current);
  }
  function loadNearEdges() {
    const root = pane.current;
    if (!root) return;
    const edge = edgeToLoad({
      busy: history.loading || history.errors.length > 0, hasOlder: history.hasOlder, hasNewer: history.hasNewer, waiting,
      followingBottom: follow.current.target?.kind === 'bottom', above: root.scrollTop, below: root.scrollHeight - root.scrollTop - root.clientHeight,
    });
    if (edge === 'newer') history.loadNewer();
    else if (edge === 'older') history.loadOlder();
  }
  const edges = useRef(loadNearEdges);
  useLayoutEffect(() => { edges.current = loadNearEdges; });

  useEffect(() => {
    const position = target?.position, root = pane.current;
    if (!position || !root) return;
    function locate() {
      if (positioned.current || !root || !position) return;
      const item = itemElement(root, position);
      if (item) { scrollTo(item); item.classList.add('located'); positioned.current = true; }
    }
    const observer = new MutationObserver(locate);
    observer.observe(root, { childList: true, subtree: true });
    locate();
    return () => observer.disconnect();
  }, [target]);
  useLayoutEffect(() => {
    if (held && !waiting) setHeld(null);
    const current = box();
    if (current) follow.current.apply(current);
    updateTurnMarker();
  }, [timeline]);
  useEffect(() => {
    const root = pane.current, content = root?.firstElementChild;
    if (!root || !content) return;
    const restore = () => { const current = box(); if (current && follow.current.apply(current)) updateTurnMarker(); edges.current(); };
    const resized = new ResizeObserver(restore), mutated = new MutationObserver(restore);
    resized.observe(content);
    mutated.observe(content, { childList: true, subtree: true, characterData: true });
    return () => { resized.disconnect(); mutated.disconnect(); };
  }, []);
  useEffect(loadNearEdges, [timeline, history.turns, history.anchor, start, history.loading, history.hasOlder, history.hasNewer, history.errors.length, waiting]);

  return {
    pane, timeline, history, activeTurn,
    jumpTo(seq: number) {
      setActiveTurn(seq);
      const element = pane.current ? turnStart(pane.current, seq) : null;
      if (element) { scrollTo(element, 'smooth'); return; }
      follow.current.set({ kind: 'turn', seq, offset: turnMargin }); setHeld(timeline); positioned.current = true;
      setStart(seq);
    },
    onScroll() {
      const current = box();
      if (current) follow.current.observe(current);
      loadNearEdges();
      updateTurnMarker();
    },
    refresh() {
      positioned.current = false;
      follow.current.set(target?.position ? null : { kind: 'bottom' });
      history.refresh();
    },
  };
}
