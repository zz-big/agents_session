// Markdown composition and code header adapted from assistant-ui (MIT).
// Copyright (c) 2026 AgentbaseAI Inc. See THIRD_PARTY_NOTICES.md.
import { memo, useState } from 'react';
import { MarkdownTextPrimitive, memoizeMarkdownComponents, type CodeHeaderProps } from '@assistant-ui/react-markdown';
import remarkGfm from 'remark-gfm';
import rehypeHighlight from 'rehype-highlight';
import labels from '../../../../i18n/desktop.zh-CN.json' with { type: 'json' };

function CodeHeader({ language, code }: CodeHeaderProps) {
  const [state, setState] = useState<'idle' | 'copied' | 'failed'>('idle');
  async function copy() {
    try { await navigator.clipboard.writeText(code); setState('copied'); }
    catch { setState('failed'); }
  }
  return <div className="aui-code-header">
    <span>{language || labels.code}</span>
    <button type="button" onClick={() => { void copy(); }} aria-live="polite">
      {state === 'copied' ? labels.copied : state === 'failed' ? labels.copyFailed : labels.copy}
    </button>
  </div>;
}

// Agent content cannot load images or navigate to local files. The renderer's
// normal URL transform remains enabled, with a stricter application policy.
const components = memoizeMarkdownComponents({
  CodeHeader,
  img: ({ alt, src }) => <span className="image-placeholder muted">[{labels.image}: {alt || labels.image}]{typeof src === 'string' && src && <> <code>{src}</code></>}</span>,
  a: ({ href, children }) => href && (/^https?:\/\//i.test(href) || href.startsWith('#')) ?
    <a href={href} target="_blank" rel="noopener noreferrer">{children}</a> : <span>{children}</span>,
  table: props => <div className="aui-table-scroll"><table {...props} /></div>,
});
const remarkPlugins = [remarkGfm];
const highlight: [typeof rehypeHighlight, { detect: boolean; ignoreMissing: boolean }] = [rehypeHighlight, { detect: false, ignoreMissing: true }];
const rehypePlugins = [highlight];

// History is already committed text. Disable streaming animation and deferred
// parsing so a search target is present when Reader positions the viewport.
export const MessageContent = memo(function MessageContent() {
  return <MarkdownTextPrimitive className="aui-markdown" components={components}
    remarkPlugins={remarkPlugins} rehypePlugins={rehypePlugins} skipHtml smooth={false} />;
});
