import fixture from '../../../i18n/desktop-demo.zh-CN.json' with { type: 'json' };
import type { HistoryItem, PageLoader, ToolCall } from '../features/sessions/history.ts';
import type { SessionSummary } from '../features/sessions/browser.ts';
import { sessionIdentity } from '../features/sessions/browser.ts';
import { searchTarget, type SearchHit } from '../features/search/search.ts';

// An explicitly selected fake external boundary. Production must never fall
// back to it when Wails or a database query fails.
const records = fixture.sessions.map(source => {
  const session = Object.freeze({ agent: source.agent, nativeId: source.nativeId });
  const summary: SessionSummary = Object.freeze({ session, title: source.title, cwd: source.cwd, provider: source.agent === 'codex' ? 'codex' : 'claudecode' });
  const items: HistoryItem[] = source.messages.flatMap(([user, assistant], turnSeq) => {
    if (user === undefined || assistant === undefined) throw new Error('demo: incomplete message pair');
    return [
    { session, turnSeq, seq: 0, kind: 'user_message' as const, text: user },
    { session, turnSeq, seq: 1, kind: 'reasoning' as const, text: source.reasoning },
    { session, turnSeq, seq: 2, kind: 'tool_call' as const, text: 'Read docs/example.md' },
    { session, turnSeq, seq: 3, kind: 'tool_result' as const, text: 'Read completed.' },
    { session, turnSeq, seq: 4, kind: 'assistant_message' as const, text: assistant },
  ];
  });
  const calls: ToolCall[] = source.messages.map((_, turnSeq) => ({ session, turnSeq, itemSeq: 2, name: 'Read', argSummary: 'docs/example.md', resultItemSeq: 3, ok: true }));
  return { summary, items, calls };
});
export const demoSessions = Object.freeze(records.map(record => record.summary));
export const loadDemoPage: PageLoader = async (request, signal) => {
  signal.throwIfAborted();
  const record = records.find(record => sessionIdentity(record.summary.session) === sessionIdentity(request.session));
  if (!record) throw new Error('demo: session not found');
  const filtered = record.items.filter(item => item.kind === request.kind && item.turnSeq >= request.fromTurn);
  const offset = request.cursor === '' ? 0 : Number(request.cursor);
  if (!Number.isSafeInteger(offset) || offset < 0) throw new Error('demo: invalid cursor');
  const items = filtered.slice(offset, offset + 2), next = offset + items.length;
  return {
    items,
    toolCalls: record.calls.filter(call => items.some(item => item.kind === 'tool_call' && item.turnSeq === call.turnSeq && item.seq === call.itemSeq)),
    next: next < filtered.length ? String(next) : '',
  };
};
export function searchDemo(text: string, provider: string): readonly SearchHit[] {
  const query = text.trim(); if (!query) return [];
  return records.filter(record => provider === 'all' || record.summary.provider === provider).flatMap(record => {
    const { session, title } = record.summary;
    const hits: SearchHit[] = title?.includes(query) ? [{ target: searchTarget(session, null, null), text: title, field: 'title' }] : [];
    for (const item of record.items) {
      if ((item.kind === 'user_message' || item.kind === 'assistant_message') && item.text?.includes(query)) {
        hits.push({ target: searchTarget(session, item.turnSeq, item.seq), text: item.text, field: item.kind === 'user_message' ? 'user_input' : 'assistant' });
      }
    }
    return hits;
  });
}
