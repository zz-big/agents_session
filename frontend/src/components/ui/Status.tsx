import type { ReactNode } from 'react';
import { labels } from '../../lib/i18n.ts';

type Loadable = Readonly<{ phase: 'loading' }> | Readonly<{ phase: 'failed'; error: Error }> | Readonly<{ phase: 'ready' }>;

export function PhaseStatus({ state, onRetry }: { state: Loadable; onRetry?: () => void }) {
  if (state.phase === 'loading') return <p className="muted" role="status">{labels.loading}</p>;
  if (state.phase === 'failed') return <p role="alert">{state.error.message} {onRetry && <button onClick={onRetry}>{labels.retry}</button>}</p>;
  return null;
}

export function AlertText({ children }: { children: ReactNode }) {
  return <p className="alert-text" role="alert">{children}</p>;
}

export function RowButton({ busy, busyKey, primary = false, type = 'button', disabled = false, onClick, children }: {
  busy: string | null;
  busyKey: string;
  primary?: boolean;
  type?: 'button' | 'submit';
  disabled?: boolean;
  onClick?: () => void;
  children: ReactNode;
}) {
  return <button type={type} className={primary ? 'row-button primary-button' : 'row-button'} disabled={busy !== null || disabled} aria-busy={busy === busyKey} onClick={onClick}>{children}</button>;
}
