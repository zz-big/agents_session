"""DeepSeek Harness: tool calls are taken from the assistant messages that
request them, not from the tool/call records asx reads."""
from collections import Counter
import re

from records import records, texts

SOURCE = re.compile(r'/session\.v4\.jsonl\.zstd$')
TOKENS = ('inputTokens', 'outputTokens', 'cacheReadTokens', 'cacheWriteTokens')


def recompute(path):
    want = dict(turns=set(), inputs=[], answers=Counter(), reasoning=Counter(), tools=Counter(), results=Counter(), responses={})
    for r in records(path):
        data = r.get('data') or {}
        message = data.get('message') or {}
        if r.get('type') == 'turn/start':
            want['turns'].add(str(data.get('turn')))
        elif r.get('type') == 'user/message' and (data.get('source') or {}).get('kind') == 'user':
            want['inputs'].append(texts(data.get('content'), '\n\n'))
        elif r.get('type') == 'tool/result':
            want['results'][message.get('toolCallId'), not message.get('isError')] += 1
        elif r.get('type') == 'assistant/message':
            for part in message.get('content') or []:
                if part.get('type') == 'tool-call':
                    want['tools'][part.get('id')] += 1
                elif part.get('type') in ('text', 'reasoning'):
                    want['answers' if part['type'] == 'text' else 'reasoning'][part.get('text') or ''] += 1
            if data.get('usage'):
                want['responses'][message.get('id')] = tuple(data['usage'].get(k) for k in TOKENS)
    return want
