#!/usr/bin/env python3
"""Recompute Codex sessions from their rollout files and compare with the database.

Only sources the database holds, unchanged since they were captured, are compared.
Token totals are checked against the running totals Codex writes itself, and
assistant messages against the second copy in response items. Opens everything
read-only and prints counts, never paths, ids or text.
"""
import collections
from concurrent.futures import ProcessPoolExecutor
import json
import os
from pathlib import Path
import re
import sqlite3
import subprocess

THREAD = re.compile(r'[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}')
CITATION = re.compile(r'<oai-mem-citation>.*?(</oai-mem-citation>|$)', re.S)  # Codex strips it from the item
TOKENS = ('input_tokens', 'output_tokens', 'cached_input_tokens', 'cache_write_input_tokens')
TOOLS = ('CommandExecution', 'McpToolCall', 'FileChange', 'WebSearch', 'CollabAgentToolCall', 'ImageView')
EXTENSIONS = ('image_gen.generation', 'web.search')


def lines(path):
    if path.suffix != '.zst':
        with path.open('rb') as f:
            yield from f
        return
    with subprocess.Popen(['zstd', '-dcq', str(path)], stdout=subprocess.PIPE) as p:
        yield from p.stdout
    if p.returncode:
        raise RuntimeError('zstd failed')


def joined(content):
    if isinstance(content, str):
        return content
    return '\n'.join(c['text'] for c in content or [] if isinstance(c, dict) and c.get('text'))


def tokens(usage):
    return [(usage or {}).get(k) or 0 for k in TOKENS]


def add(a, b, sign=1):
    return [x + sign * y for x, y in zip(a, b)]


def recompute(path):
    """Facts of one rollout, from its records alone."""
    inputs, answers, tools, copies = [], collections.Counter(), collections.Counter(), collections.Counter()
    seen, responses, turns = set(), set(), set()
    headers, start, legacy = [], None, False
    first = last = None
    grown, previous = [0] * 4, None
    for line in lines(path):
        if not line.endswith(b'\n'):
            break
        try:
            r = json.loads(line)
        except ValueError:
            continue
        p = r.get('payload') if isinstance(r, dict) else None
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
                total = tokens(p.get('thread_token_usage'))
                first = first or add(total, tokens(p.get('usage')), -1)
                last = total
        elif r.get('type') == 'response_item' and p.get('type') == 'message' and p.get('role') == 'assistant':
            text = CITATION.sub('', joined(p.get('content'))).strip()
            copies[text] += bool(text)
        elif last is None and p.get('type') == 'token_count' and (p.get('info') or {}).get('total_token_usage'):
            total = tokens(p['info']['total_token_usage'])
            step = tokens(p['info'].get('last_token_usage'))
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
                inputs.append(joined(item.get('content')))
            elif kind == 'AgentMessage':
                answers[joined(item.get('content'))] += 1
            elif kind in TOOLS or kind == 'Extension' and item.get('kind') in EXTENSIONS:
                tools[item['id']] += 1
            else:
                continue
            seen.add(key)
    return dict(inputs=inputs, answers=answers, tools=tools, usage=add(grown, add(last, first, -1)) if last else grown, turns=turns, legacy=legacy,
                running_totals=last is not None, missing_copies=sum((copies - collections.Counter(a.strip() for a in answers.elements())).values()))


def stored(db, source):
    rows = db.execute('SELECT i.kind,i.text,i.call_native_id FROM items i JOIN sessions s ON s.id=i.session_id '
                      'WHERE s.source_id=? ORDER BY i.turn,i.seq', (source,)).fetchall()
    usage = db.execute('SELECT total(u.input),total(u.output),total(u.cache_read),total(u.cache_write) FROM usage u '
                       'JOIN sessions s ON s.id=u.session_id WHERE s.source_id=?', (source,)).fetchone()
    turns = db.execute('SELECT t.native_id FROM turns t JOIN sessions s ON s.id=t.session_id WHERE s.source_id=?', (source,))
    return dict(turns={t for (t,) in turns if t}, inputs=[text for kind, text, _ in rows if kind == 'user_message'],
                answers=collections.Counter(text or '' for kind, text, _ in rows if kind == 'assistant_message'),
                tools=collections.Counter(call for kind, _, call in rows if kind == 'tool_call'),
                usage=[int(n) for n in usage])


def main():
    data = Path(os.environ.get('ASX_DATA_DIR', str(Path.home() / '.asx-dev')))
    db = sqlite3.connect((data / 'asx.db').resolve().as_uri() + '?mode=ro', uri=True)
    counts, mismatched = collections.Counter(), collections.Counter()
    sources = []
    for source, path, fingerprint in db.execute("SELECT id,path,fingerprint FROM sources WHERE agent='codex'"):
        path = Path(path)
        if not THREAD.search(path.name):
            continue
        if not path.is_file():
            counts['sources_gone'] += 1
            continue
        info = path.stat()
        if fingerprint != f'{info.st_size}:{info.st_mtime_ns}':
            counts['sources_changed_after_capture'] += 1
            continue
        sources.append((source, path))
    with ProcessPoolExecutor() as pool:
        for (source, _), want in zip(sources, pool.map(recompute, [p for _, p in sources], chunksize=8)):
            if want['legacy']:
                counts['legacy_sessions_not_compared'] += 1
                counts['legacy_answers_not_captured'] += want['missing_copies']
                continue
            got = stored(db, source)
            counts['sessions'] += 1
            counts['inputs'] += len(want['inputs'])
            counts['turns'] += len(want['turns'])
            counts['answers'] += sum(want['answers'].values())
            counts['tool_calls'] += sum(want['tools'].values())
            counts['output_tokens'] += want['usage'][1]
            counts['sessions_with_running_totals'] += want['running_totals']
            counts['answers_only_in_response_items'] += want['missing_copies']
            for fact in ('turns', 'inputs', 'answers', 'tools', 'usage'):
                mismatched[fact] += want[fact] != got[fact]
    print(json.dumps(dict(counts=counts, mismatched_sessions=mismatched), indent=2, sort_keys=True))
    if not counts['sessions'] or any(mismatched.values()):
        raise SystemExit(1)


if __name__ == '__main__':
    main()
