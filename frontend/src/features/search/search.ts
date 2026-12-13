import type { HistoryLocation, SessionIdentity } from '../sessions/history.ts';

export type SearchTarget = HistoryLocation;
export type SearchHit = Readonly<{
  target: SearchTarget;
  title: string | null;
  project: string;
  at: string | null;
  text: string;
  field: 'title' | 'user_input' | 'assistant';
}>;
export function searchTarget(session: SessionIdentity, turnSeq: number | null, itemSeq: number | null): SearchTarget {
  if ((turnSeq === null) !== (itemSeq === null)) throw new Error('search: incomplete item position');
  if (turnSeq !== null && itemSeq !== null && (!Number.isSafeInteger(turnSeq) || !Number.isSafeInteger(itemSeq) || turnSeq < 0 || itemSeq < 0)) {
    throw new Error('search: invalid item position');
  }
  return Object.freeze({ session: Object.freeze({ ...session }), position: turnSeq === null || itemSeq === null ? null : Object.freeze({ turnSeq, itemSeq }) });
}
export function plainSnippet(text: string): string {
  return text
    .replace(/```[^\n]*\n?/g, ' ')
    .replace(/^\s{0,3}(#{1,6}|>|[-*+]|\d+\.)\s+/gm, '')
    .replace(/\*\*|__|`/g, '')
    .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/\s+/g, ' ')
    .trim();
}
export type HighlightPart = Readonly<{ text: string; match: boolean }>;
export function highlight(text: string, query: string): readonly HighlightPart[] {
  if (!query) return Object.freeze([{ text, match: false }]);
  const parts: HighlightPart[] = [];
  const folds = text.toLowerCase().length === text.length && query.toLowerCase().length === query.length;
  const haystack = folds ? text.toLowerCase() : text, needle = folds ? query.toLowerCase() : query;
  let start = 0, index = haystack.indexOf(needle);
  while (index !== -1) {
    if (start < index) parts.push(Object.freeze({ text: text.slice(start, index), match: false }));
    parts.push(Object.freeze({ text: text.slice(index, index + needle.length), match: true }));
    start = index + needle.length; index = haystack.indexOf(needle, start);
  }
  if (start < text.length || parts.length === 0) parts.push(Object.freeze({ text: text.slice(start), match: false }));
  return Object.freeze(parts);
}
