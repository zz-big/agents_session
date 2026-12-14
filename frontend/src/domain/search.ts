import type { HistoryLocation } from './history.ts';

export type SearchField = 'title' | 'user_input' | 'assistant';
export type SearchHit = Readonly<{
  target: HistoryLocation;
  title: string | null;
  project: string;
  at: string | null;
  text: string;
  field: SearchField;
}>;
export type SearchPage = Readonly<{ hits: readonly SearchHit[]; next: string }>;
