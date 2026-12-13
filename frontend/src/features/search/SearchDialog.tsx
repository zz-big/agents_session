import { useEffect, useRef, useState } from 'react';
import labels from '../../../../i18n/desktop.zh-CN.json' with { type: 'json' };
import { Icon } from '../../components/ui/Icon.tsx';
import { ProviderIcon } from '../../components/ui/ProviderIcon.tsx';
import { folderName } from '../projects/projects.ts';
import { relativeTime } from '../sessions/time.ts';
import { highlight, plainSnippet, type SearchHit, type SearchTarget } from './search.ts';

type SearchPage = { hits: readonly SearchHit[]; next: string };
type SearchState = SearchPage & ({ phase: 'idle' | 'loading' | 'ready' } | { phase: 'failed'; error: Error });
type SearchDialogProps = {
  open: boolean;
  search: (query: string, cursor: string, signal: AbortSignal) => Promise<SearchPage>;
  onOpen: (target: SearchTarget) => void;
  onClose: () => void;
};
function provider(agent: string) { return agent === 'codex' || agent === 'claudecode' ? agent : 'unknown'; }
export function SearchDialog({ open, search, onOpen, onClose }: SearchDialogProps) {
  const dialog = useRef<HTMLDialogElement>(null), input = useRef<HTMLInputElement>(null);
  const [query, setQuery] = useState(''), [composing, setComposing] = useState(false);
  const [state, setState] = useState<SearchState>({ phase: 'idle', hits: [], next: '' });
  const request = useRef(new AbortController()), current = useRef(state); current.current = state;
  useEffect(() => {
    const element = dialog.current;
    if (!element) return;
    if (open && !element.open) { element.showModal(); input.current?.select(); }
    if (!open && element.open) element.close();
  }, [open]);
  async function read(cursor: string, signal: AbortSignal) {
    const previous = current.current;
    setState({ phase: 'loading', hits: cursor ? previous.hits : [], next: cursor });
    try {
      const page = await search(query.trim(), cursor, signal);
      if (signal.aborted) return;
      if (page.next && page.next === cursor) throw new Error('search: repeated cursor');
      setState({ phase: 'ready', hits: cursor ? [...previous.hits, ...page.hits] : page.hits, next: page.next });
    } catch (cause) {
      if (!signal.aborted) setState({ phase: 'failed', hits: cursor ? previous.hits : [], next: cursor, error: cause instanceof Error ? cause : new Error(String(cause)) });
    }
  }
  useEffect(() => {
    request.current.abort(); request.current = new AbortController();
    if (composing) return;
    if (!query.trim()) { setState({ phase: 'idle', hits: [], next: '' }); return; }
    setState({ phase: 'loading', hits: [], next: '' });
    const signal = request.current.signal, timer = setTimeout(() => { void read('', signal); }, 200);
    return () => { clearTimeout(timer); request.current.abort(); };
  }, [query, composing, search]);
  const now = Date.now(), needle = query.trim();
  return <dialog ref={dialog} className="search-dialog" aria-label={labels.search} onClose={onClose} onClick={event => { if (event.target === dialog.current) onClose(); }}>
    <label className="search-input"><Icon name="search" /><input ref={input} placeholder={labels.query} aria-label={labels.search} value={query}
      onCompositionStart={() => setComposing(true)} onCompositionEnd={() => setComposing(false)} onChange={event => setQuery(event.target.value)} />
      <kbd>esc</kbd></label>
    <div className="search-results">
      {state.hits.map(hit => <button key={JSON.stringify([hit.target, hit.field])} className="search-hit" onClick={() => onOpen(hit.target)}>
        <span className="hit-head"><ProviderIcon provider={provider(hit.target.session.agent)} /><strong>{hit.title ?? labels.untitled}</strong>
          <small>{[hit.project ? folderName(hit.project) : '', relativeTime(hit.at, now)].filter(Boolean).join(' · ')}</small></span>
        <span className="hit-snippet"><small className="hit-field">{labels.searchFields[hit.field]}</small>{highlight(plainSnippet(hit.text), needle).map((part, index) => part.match ? <mark key={index}>{part.text}</mark> : part.text)}</span>
      </button>)}
      {state.phase === 'loading' && <p role="status" className="empty">{labels.searching}</p>}
      {state.phase === 'failed' && <div role="alert" className="empty">{state.error.message}<button onClick={() => { void read(state.next, request.current.signal); }}>{labels.retry}</button></div>}
      {state.phase !== 'loading' && state.phase !== 'failed' && state.hits.length === 0 && <p className="empty">{needle ? labels.empty : labels.searchPrompt}</p>}
      {state.phase === 'ready' && state.next && <button className="load-more" onClick={() => { void read(state.next, request.current.signal); }}>{labels.loadMore}</button>}
    </div>
  </dialog>;
}
