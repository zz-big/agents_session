"""Grok Build: transcripts hold one copy of everything and no native ids or
tokens, so this only repeats the reading rules; tools are compared by name."""
from collections import Counter
from pathlib import Path
import re

from records import records

SOURCE = re.compile(r'/agent-transcripts/.+\.jsonl$')
QUERY = re.compile(r'<user_query>\s*(.*?)\s*</user_query>', re.S)
STAMP = re.compile(r'<timestamp>.*?</timestamp>', re.S)
CONTEXT = re.compile(r'(\s*<([a-z_]+)>.*?</\2>)*\s*', re.S)


def typed(blocks):
    """The input a user record holds, or None when every block is injected context."""
    blocks = [b.get('text') or '' for b in blocks if b.get('type') == 'text']
    if all(not QUERY.search(b) and CONTEXT.fullmatch(b) for b in blocks):
        return None
    parts = [found.group(1) if (found := QUERY.search(b)) else STAMP.sub('', b).strip() for b in blocks]
    return '\n\n'.join(p for b, p in zip(blocks, parts) if p or QUERY.search(b))


def parents(path):
    """Only the folder a subagent had before the rename names its parent."""
    home = re.split(r'/\.(?:grok|cursor)/', str(path))[0]
    return {p.parent.parent.name for p in Path(home, '.cursor/projects').glob(f'*/agent-transcripts/*/subagents/{path.name}')}


def recompute(path):
    want = dict(inputs=[], answers=Counter(), tools=Counter())
    for r in records(path):
        blocks = (r.get('message') or {}).get('content') or []
        if r.get('type'):
            continue
        if r.get('role') == 'user':
            text = typed(blocks)
            if text is not None:
                want['inputs'].append(text)
        elif r.get('role') == 'assistant':
            for b in blocks:
                if b.get('type') == 'text':
                    want['answers'][b.get('text') or ''] += 1
                elif b.get('type') == 'tool_use':
                    want['tools'][b.get('name')] += 1
    want['parents'] = parents(path) if any(want.values()) else set()  # nothing to store, no session
    return want
