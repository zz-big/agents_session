// Copyright (c) 2026 AgentbaseAI Inc. See THIRD_PARTY_NOTICES.md.
import { memo, type ComponentProps } from 'react';
import Markdown, { type Components, type ExtraProps } from 'react-markdown';
import remarkGfm from 'remark-gfm';
import rehypeHighlight from 'rehype-highlight';
import { useClipboard } from '../../../lib/clipboard.ts';
import { labels } from '../../../lib/i18n.ts';

type HastNode = { type: string; value?: string; tagName?: string; properties?: Record<string, unknown>; children?: HastNode[] };

function textOf(node: HastNode): string {
  return node.type === 'text' ? node.value ?? '' : (node.children ?? []).map(textOf).join('');
}

function languageOf(code: HastNode | undefined): string {
  const names = code?.properties?.className;
  const name = Array.isArray(names) ? names.find(n => typeof n === 'string' && n.startsWith('language-')) : undefined;
  return typeof name === 'string' ? name.slice('language-'.length) : '';
}

function CodeBlock({ node, children }: ComponentProps<'pre'> & ExtraProps) {
  const { state, copy } = useClipboard();
  const code = node?.children.find(child => child.type === 'element' && child.tagName === 'code') as HastNode | undefined;
  return <div className="code-block">
    <div className="code-header">
      <span>{languageOf(code) || labels.code}</span>
      <button type="button" onClick={() => copy(code ? textOf(code) : '')} aria-live="polite">
        {state === 'copied' ? labels.copied : state === 'failed' ? labels.copyFailed : labels.copy}
      </button>
    </div>
    <pre>{children}</pre>
  </div>;
}

const components: Components = {
  pre: CodeBlock,
  img: ({ alt, src }) => <span className="image-placeholder muted">[{labels.image}: {alt || labels.image}]{typeof src === 'string' && src && <> <code>{src}</code></>}</span>,
  a: ({ href, children }) => href && (/^https?:\/\//i.test(href) || href.startsWith('#')) ?
    <a href={href} target="_blank" rel="noopener noreferrer">{children}</a> : <span>{children}</span>,
  table: ({ node: _, ...props }) => <div className="table-scroll"><table {...props} /></div>,
};
const remarkPlugins = [remarkGfm];
const rehypePlugins: [[typeof rehypeHighlight, { detect: boolean; ignoreMissing: boolean }]] = [[rehypeHighlight, { detect: false, ignoreMissing: true }]];

export const MessageContent = memo(function MessageContent({ text }: { text: string }) {
  return <div className="markdown">
    <Markdown components={components} remarkPlugins={remarkPlugins} rehypePlugins={rehypePlugins} skipHtml>{text}</Markdown>
  </div>;
});
