import type { SessionIdentity } from './session.ts';

export const itemKinds = [
  'user_message', 'assistant_message', 'reasoning',
  'tool_call', 'tool_result', 'compaction',
] as const;
export type ItemKind = typeof itemKinds[number];
export type HistoryLocation = Readonly<{
  session: SessionIdentity;
  position: Readonly<{ turnSeq: number; itemSeq: number }> | null;
}>;
export type HistoryItem = Readonly<{
  session: SessionIdentity;
  turnSeq: number;
  seq: number;
  kind: ItemKind;
  text: string | null;
}>;
export type ToolCall = Readonly<{
  session: SessionIdentity;
  turnSeq: number;
  itemSeq: number;
  name: string;
  argSummary: string | null;
  resultItemSeq: number | null;
  ok: boolean | null;
}>;
export const attachmentKinds = ['image', 'document', 'file'] as const;
export type AttachmentKind = typeof attachmentKinds[number];
export type AttachmentRef = Readonly<{
  session: SessionIdentity;
  turnSeq: number;
  itemSeq: number;
  index: number;
  kind: AttachmentKind;
  name: string | null;
  mediaType: string;
  bytes: number;
  stored: boolean;
  path: string | null;
  openable: boolean;
}>;
export type HistoryPage = Readonly<{
  items: readonly HistoryItem[];
  toolCalls: readonly ToolCall[];
  attachments: readonly AttachmentRef[];
  next: string;
}>;
export type Direction = 'older' | 'newer';
export const directions: readonly Direction[] = ['older', 'newer'];
export type PageRequest = Readonly<{
  session: SessionIdentity;
  anchor: number | null;
  direction: Direction;
  kind: ItemKind;
  cursor: string;
}>;
export type HistoryPosition = NonNullable<HistoryLocation['position']>;
export function itemKey(turnSeq: number, seq: number): string {
  return `${turnSeq}:${seq}`;
}
export type OutlineTurn = Readonly<{ seq: number; prompt: string }>;
export type AttachmentKey = Pick<AttachmentRef, 'session' | 'turnSeq' | 'itemSeq' | 'index'>;
export type AttachmentContent = Readonly<{ fileName: string; mediaType: string; data: Uint8Array }>;
export function historyLocation(session: SessionIdentity, turnSeq: number | null, itemSeq: number | null): HistoryLocation {
  if ((turnSeq === null) !== (itemSeq === null)) throw new Error('history: incomplete item position');
  return Object.freeze({ session: Object.freeze({ ...session }), position: turnSeq === null || itemSeq === null ? null : Object.freeze({ turnSeq, itemSeq }) });
}
