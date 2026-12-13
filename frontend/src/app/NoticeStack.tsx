import { Component, useEffect, useSyncExternalStore, type ReactNode } from 'react';
import labels from '../../../i18n/desktop.zh-CN.json' with { type: 'json' };
import { notices, type Notice } from './notices.ts';

const noticeLifetime = 10000;

function NoticeRow({ notice }: { notice: Notice }) {
  useEffect(() => {
    const timer = setTimeout(() => notices.dismiss(notice.id), noticeLifetime);
    return () => clearTimeout(timer);
  }, [notice.id]);
  return <div className="notice" role="alert">
    <span>{notice.message}</span>
    <button onClick={() => notices.dismiss(notice.id)}>{labels.close}</button>
  </div>;
}

export function NoticeStack() {
  const list = useSyncExternalStore(notices.subscribe, notices.snapshot, notices.snapshot);
  return list.length > 0 ? <div className="notices">{list.map(notice => <NoticeRow key={notice.id} notice={notice} />)}</div> : null;
}

export class ErrorBoundary extends Component<{ fallback: (error: Error, reset: () => void) => ReactNode; children: ReactNode }, { error: Error | null }> {
  override state: { error: Error | null } = { error: null };
  static getDerivedStateFromError(cause: unknown) { return { error: cause instanceof Error ? cause : new Error(String(cause)) }; }
  override componentDidCatch(cause: unknown) { notices.push(cause); }
  override render() {
    return this.state.error ? this.props.fallback(this.state.error, () => this.setState({ error: null })) : this.props.children;
  }
}

export function reportUncaught(target: Window) {
  target.addEventListener('error', event => { notices.push(event.error ?? event.message); });
  target.addEventListener('unhandledrejection', event => { notices.push(event.reason); });
}
