import { sessionKey, type SessionPage, type SessionSummary } from '../../domain/session.ts';
import { toError } from '../../lib/errors.ts';
import { checkNextCursor, mergeRows } from '../../lib/pager.ts';

export type SessionLoader = (project: string, cursor: string, signal: AbortSignal) => Promise<SessionPage>;
export type SessionListState =
  | { phase: 'loading'; sessions: readonly SessionSummary[]; next: string }
  | { phase: 'ready'; sessions: readonly SessionSummary[]; next: string }
  | { phase: 'failed'; sessions: readonly SessionSummary[]; next: string; error: Error };

export class SessionList {
  state: SessionListState = { phase: 'loading', sessions: [], next: '' };
  private readonly load: SessionLoader;
  private readonly project: string;
  private readonly publish: (state: SessionListState) => void;
  private current = new AbortController();
  private generation = 0;
  private pending = false;
  private extended = false;

  constructor(load: SessionLoader, project: string, publish: (state: SessionListState) => void) {
    this.load = load;
    this.project = project;
    this.publish = publish;
  }

  start(): void { void this.request(false); }
  loadMore(): void { void this.request(true); }
  reset(): void { void this.request(false); }
  retry(): void { void this.request(this.state.next !== ''); }
  refreshFirstPage(): void {
    if (!this.pending && !this.extended && this.state.phase === 'ready') void this.request(false);
  }
  stop(): void { this.current.abort(); this.generation++; this.pending = false; }

  private set(state: SessionListState): void { this.state = state; this.publish(state); }

  private async request(more: boolean): Promise<void> {
    if (more && this.pending) return;
    if (!more) { this.current.abort(); this.current = new AbortController(); this.generation++; }
    const epoch = this.generation, signal = this.current.signal, before = this.state;
    const cursor = more ? before.next : '';
    if (more && !cursor) return;
    this.pending = true;
    this.set({ phase: 'loading', sessions: before.sessions, next: before.next });
    try {
      const page = await this.load(this.project, cursor, signal);
      if (signal.aborted || epoch !== this.generation) return;
      checkNextCursor('sessions', cursor, page.next);
      this.extended = more;
      this.set({ phase: 'ready', sessions: mergeRows(more ? before.sessions : [], page.sessions, row => sessionKey(row.session)), next: page.next });
    } catch (cause) {
      if (!signal.aborted && epoch === this.generation) this.set({ phase: 'failed', sessions: before.sessions, next: cursor, error: toError(cause) });
    } finally { if (epoch === this.generation) this.pending = false; }
  }
}
