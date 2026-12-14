import type { HistoryLocation } from './history.ts';

export const searchFields = ['title', 'user_input', 'assistant'] as const;
export type SearchField = typeof searchFields[number];
export type SearchHit = Readonly<{
  target: HistoryLocation;
  title: string | null;
  project: string;
  at: string | null;
  text: string;
  field: SearchField;
}>;
export type SearchPage = Readonly<{ hits: readonly SearchHit[]; next: string }>;
