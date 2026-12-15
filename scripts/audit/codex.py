"""Codex: token totals are checked against the running totals Codex writes
itself, and assistant messages against the second copy in response items."""
from collections import Counter
import re

from records import add, numbers, records, texts

SOURCE = re.compile(r'[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}[^/]*$')
CITATION = re.compile(r'<oai-mem-citation>.*?(</oai-mem-citation>|$)', re.S)  # Codex strips it from the item
TOKENS = ('input_tokens', 'output_tokens', 'cached_input_tokens', 'cache_write_input_tokens')
TOOLS = ('CommandExecution', 'McpToolCall', 'FileChange', 'WebSearch', 'CollabAgentToolCall', 'ImageView')
EXTENSIONS = ('image_gen.generation', 'web.search')


def recompute(path):
    """Facts of one rollout, from its records alone."""
    inputs, answers, tools, copies = [], Counter(), Counter(), Counter()
    seen, responses, turns = set(), set(), set()
    headers, start, legacy = [], None, False
    first = last = None
    grown, previous = (0,) * 4, None
    for r in records(path):
        p = r.get('payload')
        if not isinstance(p, dict):
            continue
        if r.get('type') == 'session_meta':
            if not headers:
                start, legacy = p.get('subagent_history_start_ordinal'), p.get('history_mode') != 'paginated'
            headers.append(p.get('id'))
            continue
        if len(headers) > 1 and start and r.get('ordinal', start) < start:
            continue  # copied from the parent this subagent was forked from
        if p.get('turn_id') and (r.get('type') == 'token_usage_record' or p.get('type') in ('task_started', 'item_completed')):
            turns.add(p['turn_id'])
        if r.get('type') == 'token_usage_record':
            if p.get('response_id') not in responses:
                responses.add(p.get('response_id'))
                total = numbers(p.get('thread_token_usage'), TOKENS)
                first = first or add(total, numbers(p.get('usage'), TOKENS), -1)
                last = total
        elif r.get('type') == 'response_item' and p.get('type') == 'message' and p.get('role') == 'assistant':
            text = CITATION.sub('', texts(p.get('content'))).strip()
            copies[text] += bool(text)
        elif last is None and p.get('type') == 'token_count' and (p.get('info') or {}).get('total_token_usage'):
            total = numbers(p['info']['total_token_usage'], TOKENS)
            step = numbers(p['info'].get('last_token_usage'), TOKENS)
            if previous is not None:
                change = add(total, previous, -1)
                step = step if min(change) < 0 else change
            grown, previous = add(grown, step), total
        elif p.get('type') == 'item_completed':
            item = p.get('item') or {}
            kind, key = item.get('type'), (p.get('turn_id'), item.get('id'))
            if not item.get('id') or key in seen:
                continue
            if kind == 'UserMessage':
                inputs.append(texts(item.get('content')))
            elif kind == 'AgentMessage':
                answers[texts(item.get('content'))] += 1
            elif kind in TOOLS or kind == 'Extension' and item.get('kind') in EXTENSIONS:
                tools[item['id']] += 1
            else:
                continue
            seen.add(key)
    missing = sum((copies - Counter(a.strip() for a in answers.elements())).values())
    if legacy:
        return dict(counts=dict(legacy_sessions_not_compared=1, legacy_answers_not_captured=missing))
    return dict(inputs=inputs, answers=answers, tools=tools, turns=turns, usage=add(grown, add(last, first, -1)) if last else grown,
                counts=dict(sessions_with_running_totals=last is not None, answers_only_in_response_items=missing))
