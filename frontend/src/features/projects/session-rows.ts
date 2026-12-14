const collapsedRows = 8;

type RowAction = 'expand' | 'loadMore' | null;

interface SessionRows<T> {
  rows: readonly T[];
  more: RowAction;
  collapse: boolean;
}

export function sessionRows<T>(sessions: readonly T[], next: string, expanded: boolean, isChosen: (row: T) => boolean): SessionRows<T> {
  if (expanded) return { rows: sessions, more: next ? 'loadMore' : null, collapse: true };
  const rows = sessions.slice(0, collapsedRows);
  const chosen = sessions.slice(collapsedRows).find(isChosen);
  const more = sessions.length > collapsedRows || next ? 'expand' : null;
  return { rows: chosen ? [...rows, chosen] : rows, more, collapse: false };
}
