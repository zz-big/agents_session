import labels from '../../../../i18n/desktop.zh-CN.json' with { type: 'json' };
import type { AttachmentRef } from './history.ts';

export type AttachmentKey = Pick<AttachmentRef, 'session' | 'turnSeq' | 'itemSeq' | 'index'>;
export type AttachmentContent = Readonly<{ fileName: string; mediaType: string; data: Uint8Array }>;
export type AttachmentAccess = Readonly<{
  load: (key: AttachmentKey, signal: AbortSignal) => Promise<AttachmentContent>;
  save: (key: AttachmentKey, signal: AbortSignal) => Promise<boolean>;
  reveal: (key: AttachmentKey, signal: AbortSignal) => Promise<void>;
  open: (key: AttachmentKey, signal: AbortSignal) => Promise<void>;
  report: (cause: unknown) => void;
}>;
export type Preview = 'image' | 'pdf' | 'text' | 'none';

export function attachmentId(ref: AttachmentKey): string {
  return `${ref.session.agent}/${ref.session.nativeId}/${ref.turnSeq}/${ref.itemSeq}/${ref.index}`;
}

export function previewOf(ref: Pick<AttachmentRef, 'kind' | 'mediaType'>): Preview {
  const media = ref.mediaType.toLowerCase();
  if (media.startsWith('image/') && media !== 'image/svg+xml') return 'image';
  if (media === 'application/pdf') return 'pdf';
  if (media.startsWith('text/') || ['application/json', 'application/xml', 'application/x-yaml', 'application/yaml'].includes(media)) return 'text';
  return 'none';
}

export function isReference(ref: Pick<AttachmentRef, 'path' | 'stored'>): boolean {
  return ref.path !== null && !ref.stored;
}

export function attachmentTitle(ref: Pick<AttachmentRef, 'kind' | 'name'>): string {
  if (ref.name) return ref.name.split('/').pop() || ref.name;
  return ref.kind === 'image' ? labels.attachmentImage : ref.kind === 'document' ? labels.attachmentDocument : labels.attachmentFile;
}

export function formatBytes(value: number): string {
  if (value < 1024) return `${value} B`;
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KB`;
  return `${(value / 1024 / 1024).toFixed(1)} MB`;
}

export type LoadedContent = Readonly<{ content: AttachmentContent; url: string }>;
export type ContentCache = Readonly<{
  get: (key: AttachmentKey) => Promise<LoadedContent>;
  dispose: () => void;
}>;

export function createContentCache(load: AttachmentAccess['load']): ContentCache {
  const entries = new Map<string, Promise<LoadedContent>>();
  const urls: string[] = [];
  const controller = new AbortController();
  return {
    get(key) {
      if (controller.signal.aborted) return Promise.reject(new Error('attachments: cache disposed'));
      const id = attachmentId(key), existing = entries.get(id);
      if (existing) return existing;
      const pending = load(key, controller.signal).then(content => {
        const url = URL.createObjectURL(new Blob([content.data as BlobPart], { type: content.mediaType }));
        if (controller.signal.aborted) { URL.revokeObjectURL(url); throw new Error('attachments: cache disposed'); }
        urls.push(url);
        return { content, url };
      });
      pending.catch(() => { entries.delete(id); });
      entries.set(id, pending);
      return pending;
    },
    dispose() {
      controller.abort();
      entries.clear();
      for (const url of urls.splice(0)) URL.revokeObjectURL(url);
    },
  };
}
