import './about.css';
import { useState } from 'react';
import type { About } from '../../domain/about.ts';
import { useAsync, useLatestSignal } from '../../lib/async.ts';
import { useClipboard } from '../../lib/clipboard.ts';
import { toError } from '../../lib/errors.ts';
import { labels } from '../../lib/i18n.ts';
import { AlertText, PhaseStatus } from '../../components/ui/Status.tsx';

export interface AboutGateway {
  about(signal: AbortSignal): Promise<About>;
  openLatestRelease(signal: AbortSignal): Promise<void>;
  openRepository(signal: AbortSignal): Promise<void>;
  openIssues(signal: AbortSignal): Promise<void>;
}

function CopyButton({ text }: { text: string }) {
  const { state, copy } = useClipboard();
  return <button className="row-button" onClick={() => copy(text)}>
    <span role="status">{state === 'copied' ? labels.copied : state === 'failed' ? labels.copyFailed : labels.copy}</span>
  </button>;
}

export function AboutSection({ gateway }: { gateway: AboutGateway }) {
  const about = useAsync(signal => gateway.about(signal), [gateway]);
  const [error, setError] = useState<Error | null>(null);
  const latest = useLatestSignal();
  function open(visit: (signal: AbortSignal) => Promise<void>) {
    const signal = latest.next();
    setError(null);
    visit(signal).catch(cause => { if (!signal.aborted) setError(toError(cause)); });
  }
  if (about.phase !== 'ready') return <PhaseStatus state={about} />;
  const { name, version, system, installCommand } = about.value;
  const title = [name, version].filter(Boolean).join(' ');
  return <>
    <section className="settings-section" aria-labelledby="about-version">
      <div className="about-version">
        <div><h2 id="about-version">{title}</h2><small>{system}</small></div>
        <CopyButton text={`${title} (${system})`} />
      </div>
      <div className="about-links">
        <button className="row-button" onClick={() => open(gateway.openLatestRelease)}>{labels.aboutLatest}</button>
        <button className="row-button" onClick={() => open(gateway.openRepository)}>{labels.aboutRepository}</button>
        <button className="row-button" onClick={() => open(gateway.openIssues)}>{labels.aboutIssues}</button>
      </div>
      {error && <AlertText>{error.message}</AlertText>}
    </section>
    <section className="settings-section" aria-labelledby="about-update">
      <h2 id="about-update">{labels.update}</h2>
      <p className="muted">{labels.aboutUpdateHint}</p>
      <div className="about-command"><code>{installCommand}</code><CopyButton text={installCommand} /></div>
    </section>
    <section className="settings-section" aria-label={labels.about}><p className="muted">{labels.localOnly}</p></section>
  </>;
}
