export function checkNextCursor(scope: string, cursor: string, next: string): void {
  if (next && next === cursor) throw new Error(`${scope}: repeated cursor`);
}

export function mergeRows<T>(previous: readonly T[], page: readonly T[], key: (row: T) => string): readonly T[] {
  const rows = new Map(previous.map(row => [key(row), row]));
  for (const row of page) rows.set(key(row), row);
  return [...rows.values()];
}
