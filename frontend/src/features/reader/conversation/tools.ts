const preferred = ['command', 'cmd', 'file_path', 'path', 'pattern', 'query', 'url', 'description', 'prompt', 'skill'];

export function toolLabel(name: string): string {
  const server = /^mcp__.+?__(.+)$/.exec(name);
  return server?.[1] ?? name;
}
function unescape(value: string): string {
  return value.replace(/\\(["\\/bfnrt])/g, (_, c: string) => ({ b: '', f: '', n: ' ', r: ' ', t: ' ' } as Record<string, string>)[c] ?? c);
}
export function toolDetail(argSummary: string | null): string {
  if (!argSummary) return '';
  const trimmed = argSummary.trim();
  if (!trimmed.startsWith('{')) return trimmed;
  try {
    const parsed: unknown = JSON.parse(trimmed);
    if (parsed && typeof parsed === 'object' && !Array.isArray(parsed)) {
      const record = parsed as Record<string, unknown>;
      for (const key of preferred) if (typeof record[key] === 'string') return record[key] as string;
      const first = Object.values(record).find(value => typeof value === 'string');
      if (typeof first === 'string') return first;
    }
    return trimmed;
  } catch {
    for (const key of preferred) {
      const match = new RegExp(`"${key}"\\s*:\\s*"((?:[^"\\\\]|\\\\.)*)`).exec(trimmed);
      if (match?.[1] !== undefined) return unescape(match[1]);
    }
    const first = /^\{\s*"[^"]*"\s*:\s*"((?:[^"\\]|\\.)*)/.exec(trimmed);
    return first?.[1] !== undefined ? unescape(first[1]) : trimmed;
  }
}
