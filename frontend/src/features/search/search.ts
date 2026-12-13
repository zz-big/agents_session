import type { HistoryLocation, SessionIdentity } from '../sessions/history.ts';

export type SearchTarget = HistoryLocation;
export type SearchHit = Readonly<{
  target: SearchTarget;
  text: string;
  field: 'title' | 'user_input' | 'assistant';
}>;
// A title hit has no position. Zero is a real original sequence number.
export function searchTarget(session: SessionIdentity, turnSeq: number | null, itemSeq: number | null): SearchTarget {
  if ((turnSeq === null) !== (itemSeq === null)) throw new Error('search: incomplete item position');
  if (turnSeq !== null && itemSeq !== null && (!Number.isSafeInteger(turnSeq) || !Number.isSafeInteger(itemSeq) || turnSeq < 0 || itemSeq < 0)) {
    throw new Error('search: invalid item position');
  }
  return Object.freeze({ session: Object.freeze({ ...session }), position: turnSeq === null || itemSeq === null ? null : Object.freeze({ turnSeq, itemSeq }) });
}
export type HighlightPart = Readonly<{ text: string; match: boolean }>;
// Return text nodes, not HTML. UI renderers never interpolate a search term
// into markup or a regular expression, including hostile or partial input.
export function highlight(text: string, query: string): readonly HighlightPart[] {
  if (!query) return Object.freeze([{ text, match: false }]);
  const parts: HighlightPart[] = [];
  let start = 0, index = text.indexOf(query);
  while (index !== -1) {
    if (start < index) parts.push(Object.freeze({ text: text.slice(start, index), match: false }));
    parts.push(Object.freeze({ text: text.slice(index, index + query.length), match: true }));
    start = index + query.length; index = text.indexOf(query, start);
  }
  if (start < text.length || parts.length === 0) parts.push(Object.freeze({ text: text.slice(start), match: false }));
  return Object.freeze(parts);
}
