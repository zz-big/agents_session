"""Kimi: inputs and tokens are taken from the second copies Kimi writes (the
messages sent to the model, usage.record), not from the records asx reads."""
from collections import Counter
import re

from records import add, numbers, records, texts

SOURCE = re.compile(r'/agents/main/wire\.jsonl$')
TOKENS = ('inputOther', 'output', 'inputCacheRead', 'inputCacheCreation')
TYPED = ('user', 'skill_activation', 'plugin_command', 'shell_command')
META = re.compile(r'\A<meta\s[^<>\n]*/>\n')
ATTACHMENT = re.compile(r'<attachment>\{[^\n]*?\}</attachment>')


def typed(content):
    text = META.sub('', texts(content, '\n\n'))
    return ATTACHMENT.sub('', text).rstrip(' \n') if ATTACHMENT.search(text) else text


def recompute(path):
    want = dict(turns=set(), inputs=[], answers=Counter(), reasoning=Counter(), tools=Counter(), results=Counter(), usage=(0,) * 4)
    for r in records(path):
        event = r.get('event') or {}
        kind, part = event.get('type'), event.get('part') or {}
        if r.get('type') == 'context.append_message':
            message = r.get('message') or {}
            if message.get('role') == 'user' and (message.get('origin') or {}).get('kind') in TYPED:
                want['inputs'].append(typed(message.get('content')))
        elif r.get('type') == 'usage.record':
            want['usage'] = add(want['usage'], numbers(r.get('usage'), TOKENS))
        elif kind in ('content.part', 'tool.call', 'step.end') and event.get('turnId'):
            want['turns'].add(event['turnId'])
        if kind == 'content.part' and part.get('type') == 'text':
            want['answers'][part.get('text') or ''] += 1
        elif kind == 'content.part' and part.get('type') == 'think':
            want['reasoning'][part.get('think') or ''] += 1
        elif kind == 'tool.call':
            want['tools'][event.get('toolCallId')] += 1
        elif kind == 'tool.result':
            want['results'][event.get('toolCallId'), not (event.get('result') or {}).get('isError')] += 1
    return want
