import type { ThreadMessageLike } from '@assistant-ui/react';
import labels from '../../../../i18n/desktop.zh-CN.json' with { type: 'json' };
import type { TimelineEntry } from './timeline.ts';

// Convert entries independently: neither adjacent replies nor cross-turn tool
// results may be joined by the UI runtime. The timeline still owns association.
export function assistantMessage(entry: TimelineEntry): ThreadMessageLike {
  const { item } = entry;
  const id = JSON.stringify([item.session.agent, item.session.nativeId, item.turnSeq, item.seq]);
  const text = item.text ?? labels.unknownText;
  if (item.kind === 'user_message') return { id, role: 'user', content: [{ type: 'text', text }] };
  const status = { type: 'complete', reason: 'unknown' } as const;
  if (entry.type === 'tool') {
    return { id, role: 'assistant', status, content: [{
      type: 'tool-call', toolCallId: id, toolName: entry.call?.name ?? 'unknown',
      // This is the stored summary, not a claim to reconstruct original JSON.
      args: {}, argsText: entry.call?.argSummary ?? item.text ?? '',
      ...(entry.result.status === 'loaded' ? { result: entry.result.item.text } : {}),
      ...(entry.call?.ok === null || !entry.call ? {} : { isError: !entry.call.ok }),
    }] };
  }
  return { id, role: 'assistant', status, content: [{
    type: item.kind === 'reasoning' ? 'reasoning' : 'text', text,
  }] };
}
