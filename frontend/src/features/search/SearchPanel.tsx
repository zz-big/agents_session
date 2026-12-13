import { useEffect, useRef, useState } from 'react';
import labels from '../../../../i18n/desktop.zh-CN.json' with { type: 'json' };
import { Icon } from '../../components/ui/Icon.tsx';
import { highlight, type SearchHit, type SearchTarget } from './search.ts';

type SearchPage = { hits: readonly SearchHit[]; next: string };
type SearchState = SearchPage & ({ phase: 'idle' | 'loading' | 'ready' } | { phase: 'failed'; error: Error });
type SearchPanelProps = {
  search: (query: string, cursor: string, signal: AbortSignal) => Promise<SearchPage>;
  onOpen: (target: SearchTarget) => void;
  onBack: () => void;
};
export function SearchPanel({ search, onOpen, onBack }: SearchPanelProps) {
  const [query, setQuery] = useState(''), [composing, setComposing] = useState(false);
  const [state, setState] = useState<SearchState>({ phase: 'idle', hits: [], next: '' });
  const request = useRef(new AbortController()), current = useRef(state); current.current = state;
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
    const signal = request.current.signal, timer = setTimeout(() => { void read('', signal); }, 200);
    return () => { clearTimeout(timer); request.current.abort(); };
  }, [query, composing, search]);
  return <div className="search-panel">
    <header className="search-header"><button onClick={onBack} aria-label={labels.back}>‹</button><span>{labels.search}</span></header>
    <label className="search-input"><Icon name="search" /><input placeholder={labels.query} aria-label={labels.search} value={query} onCompositionStart={() => setComposing(true)} onCompositionEnd={() => setComposing(false)} onChange={event => setQuery(event.target.value)} /></label>
    <div className="search-results">
      {state.hits.map(hit => <button key={JSON.stringify([hit.target, hit.field])} onClick={() => onOpen(hit.target)}><small>{labels.searchFields[hit.field]}</small><span>{highlight(hit.text, query.trim()).map((part, index) => part.match ? <mark key={index}>{part.text}</mark> : part.text)}</span></button>)}
      {state.phase === 'loading' && <p role="status" className="empty">{labels.loading}</p>}
      {state.phase === 'failed' && <div role="alert" className="empty">{state.error.message}<button onClick={() => { void read(state.next, request.current.signal); }}>{labels.retry}</button></div>}
      {state.phase !== 'loading' && state.phase !== 'failed' && state.hits.length === 0 && <p className="empty">{query.trim() ? labels.empty : labels.searchPrompt}</p>}
      {state.phase === 'ready' && state.next && <button className="load-more" onClick={() => { void read(state.next, request.current.signal); }}>{labels.loadMore}</button>}
    </div>
  </div>;
}
