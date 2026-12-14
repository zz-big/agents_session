import { useEffect, useRef, useState } from 'react';
import { useLatestSignal } from '../../../lib/async.ts';
import { labels } from '../../../lib/i18n.ts';
import { Icon } from '../../../components/ui/Icon.tsx';
import type { AttachmentRef } from '../../../domain/history.ts';
import { formatBytes } from '../../../lib/format.ts';
import { attachmentId, attachmentTitle, createContentCache, isReference, previewOf, type AttachmentAccess, type ContentCache, type LoadedContent } from './attachments.ts';

type Loaded = { phase: 'idle' } | { phase: 'loading' } | { phase: 'failed' } | ({ phase: 'ready' } & LoadedContent);

function useContent(ref: AttachmentRef, access: AttachmentAccess, cache: ContentCache | null, enabled: boolean): Loaded {
  const [state, setState] = useState<Loaded>({ phase: 'idle' });
  const id = attachmentId(ref);
  useEffect(() => {
    if (!enabled || !cache) return;
    let current = true;
    setState({ phase: 'loading' });
    cache.get(ref).then(loaded => { if (current) setState({ phase: 'ready', ...loaded }); }, cause => {
      if (!current) return;
      setState({ phase: 'failed' }); access.report(cause);
    });
    return () => { current = false; };
  }, [id, access, cache, enabled]);
  return state;
}

function useVisible<T extends Element>(): [React.RefObject<T | null>, boolean] {
  const element = useRef<T>(null), [visible, setVisible] = useState(false);
  useEffect(() => {
    const target = element.current;
    if (!target || visible) return;
    if (typeof IntersectionObserver === 'undefined') { setVisible(true); return; }
    const observer = new IntersectionObserver(entries => {
      if (entries.some(entry => entry.isIntersecting)) { setVisible(true); observer.disconnect(); }
    }, { rootMargin: '400px 0px' });
    observer.observe(target);
    return () => observer.disconnect();
  }, [visible]);
  return [element, visible];
}

function SaveButton({ attachment, access, compact = false }: { attachment: AttachmentRef; access: AttachmentAccess; compact?: boolean }) {
  const [saved, setSaved] = useState(false), latest = useLatestSignal();
  async function save() {
    const signal = latest.next();
    try { const done = await access.save(attachment, signal); if (!signal.aborted) setSaved(done); }
    catch (cause) { if (!signal.aborted) access.report(cause); }
  }
  return <button className="attachment-action" onClick={() => { void save(); }} aria-live="polite" title={labels.attachmentSave} aria-label={compact ? (saved ? labels.attachmentSaved : labels.attachmentSave) : undefined}>
    <Icon name={saved ? 'check' : 'download'} />{!compact && <span>{saved ? labels.attachmentSaved : labels.attachmentSave}</span>}
  </button>;
}

function LocalAction({ attachment, access, action, label }: { attachment: AttachmentRef; access: AttachmentAccess; action: (key: AttachmentRef, signal: AbortSignal) => Promise<void>; label: string }) {
  const latest = useLatestSignal();
  async function run() {
    const signal = latest.next();
    try { await action(attachment, signal); }
    catch (cause) { if (!signal.aborted) access.report(cause); }
  }
  return <button className="attachment-action" onClick={() => { void run(); }}>{label}</button>;
}

function Viewer({ attachment, access, cache, onClose }: { attachment: AttachmentRef; access: AttachmentAccess; cache: ContentCache; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const state = useContent(attachment, access, cache, true), preview = previewOf(attachment);
  useEffect(() => { const element = dialog.current; if (element && !element.open) element.showModal(); }, []);
  let body;
  if (state.phase === 'loading' || state.phase === 'idle') body = <p className="muted" role="status">{labels.loading}</p>;
  else if (state.phase === 'failed') body = null;
  else if (preview === 'image') body = <img src={state.url} alt={attachmentTitle(attachment)} />;
  else if (preview === 'pdf') body = <iframe src={state.url} title={attachmentTitle(attachment)} />;
  else if (preview === 'text') body = <pre>{new TextDecoder().decode(state.content.data)}</pre>;
  else body = <p className="muted">{labels.attachmentNoPreview}</p>;
  return <dialog ref={dialog} className={`attachment-viewer preview-${preview}`} onClose={onClose}
    onClick={event => { if (event.target === dialog.current) dialog.current.close(); }}>
    <header>
      <span className="attachment-viewer-title">{attachmentTitle(attachment)}</span>
      <small className="muted">{attachment.mediaType} · {formatBytes(attachment.bytes)}</small>
      <SaveButton attachment={attachment} access={access} />
      <button onClick={() => dialog.current?.close()} aria-label={labels.close}><Icon name="close" /></button>
    </header>
    <div className="attachment-viewer-body">{body}</div>
  </dialog>;
}

function Thumbnail({ attachment, access, cache, onOpen }: { attachment: AttachmentRef; access: AttachmentAccess; cache: ContentCache | null; onOpen: () => void }) {
  const [element, visible] = useVisible<HTMLButtonElement>();
  const state = useContent(attachment, access, cache, visible);
  return <button ref={element} className="attachment-thumb" onClick={onOpen} title={attachmentTitle(attachment)} aria-label={`${labels.attachmentView} ${attachmentTitle(attachment)}`}>
    {state.phase === 'ready' ? <img src={state.url} alt="" /> : <span className="muted">{state.phase === 'failed' ? labels.image : '…'}</span>}
  </button>;
}

function Card({ attachment, access, onOpen }: { attachment: AttachmentRef; access: AttachmentAccess; onOpen: () => void }) {
  const reference = isReference(attachment);
  return <div className={reference ? 'attachment-card attachment-reference' : 'attachment-card'}>
    <Icon name="file" />
    <div className="attachment-card-text">
      <span className="attachment-card-title">{attachmentTitle(attachment)}</span>
      {reference ?
        <small className="muted attachment-card-path" title={attachment.path ?? undefined}>{labels.attachmentReference} · {attachment.path}</small> :
        <small className="muted">{attachment.stored ? `${attachment.mediaType} · ${formatBytes(attachment.bytes)}` : `${labels.attachmentNotStored} · ${formatBytes(attachment.bytes)}`}</small>}
    </div>
    {reference && <>
      {attachment.openable && access.open && <LocalAction attachment={attachment} access={access} action={access.open} label={labels.attachmentOpen} />}
      {access.reveal && <LocalAction attachment={attachment} access={access} action={access.reveal} label={labels.attachmentReveal} />}
    </>}
    {attachment.stored && <>
      <button className="attachment-action" onClick={onOpen}>{labels.attachmentView}</button>
      <SaveButton attachment={attachment} access={access} compact />
    </>}
  </div>;
}

export function Attachments({ attachments, access }: { attachments: readonly AttachmentRef[]; access: AttachmentAccess }) {
  const [open, setOpen] = useState<AttachmentRef | null>(null);
  const [cache, setCache] = useState<ContentCache | null>(null);
  useEffect(() => {
    const created = createContentCache(access.load);
    setCache(created);
    return () => created.dispose();
  }, [access]);
  if (attachments.length === 0) return null;
  return <div className="attachments" aria-label={labels.attachmentsLabel}>
    {attachments.map(attachment => {
      const id = attachmentId(attachment);
      return attachment.stored && previewOf(attachment) === 'image' ?
        <Thumbnail key={id} attachment={attachment} access={access} cache={cache} onOpen={() => setOpen(attachment)} /> :
        <Card key={id} attachment={attachment} access={access} onOpen={() => setOpen(attachment)} />;
    })}
    {open && cache && <Viewer attachment={open} access={access} cache={cache} onClose={() => setOpen(null)} />}
  </div>;
}
