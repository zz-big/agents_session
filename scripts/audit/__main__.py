"""Recompute captured sessions from the agents' own files and compare with the database.

make dev-audit [AGENT=kimi]. Each agent module reads the files independently of
the Go parsers. Only sources the database holds, unchanged since they were
captured, are compared. Opens everything read-only and prints counts, never
paths, ids or text.
"""
import collections
from concurrent.futures import ProcessPoolExecutor
import json
import os
from pathlib import Path
import sqlite3
import sys

import antigravity
import claudecode
import codex
import deepseek
import grokbuild
import kimi

AGENTS = {m.__name__: m for m in (codex, claudecode, grokbuild, kimi, deepseek, antigravity)}


def stored(db, source):
    """Every fact a module may recompute, as the database holds it for one source."""
    def rows(query):
        return db.execute(query + ' JOIN sessions s ON s.id=x.session_id WHERE s.source_id=?', (source,)).fetchall()
    items = sorted(rows('SELECT x.turn,x.seq,x.kind,x.text,coalesce(x.call_native_id,x.call_name),x.result_call_seq,x.result_ok FROM items x'))
    usage = rows('SELECT x.key,x.turn,x.input,x.output,x.cache_read,x.cache_write FROM usage x')
    attached = collections.Counter(rows('SELECT x.turn,x.item_seq FROM attachments x'))
    calls = {(turn, seq): call for turn, seq, kind, _, call, _, _ in items if kind == 'tool_call'}
    inputs = [(turn, seq, text) for turn, seq, kind, text, *_ in items if kind == 'user_message']
    order = {turn: i for i, (turn, _, _) in reversed(list(enumerate(inputs)))}

    def texts(wanted):
        return collections.Counter(text or '' for _, _, kind, text, *_ in items if kind == wanted)
    parents = db.execute('SELECT parent_id FROM sessions WHERE source_id=? AND parent_id IS NOT NULL', (source,))
    return dict(parents={p for (p,) in parents}, turns={t for (t,) in rows('SELECT x.native_id FROM turns x') if t},
                inputs=[text for _, _, text in inputs], attached=[attached[turn, seq] for turn, seq, _ in inputs],
                answers=texts('assistant_message'), reasoning=texts('reasoning'), tools=collections.Counter(calls.values()),
                results=collections.Counter((calls.get((turn, call)), bool(ok)) for turn, _, kind, _, _, call, ok in items if kind == 'tool_result'),
                usage=tuple(sum(row[i] or 0 for row in usage) for i in range(2, 6)),
                responses={key: tuple(tokens) for key, _, *tokens in usage}, owners={key: order.get(turn) for key, turn, *_ in usage})


def size(fact, value):
    if fact == 'usage':
        return value[1]
    return sum(value.values()) if isinstance(value, collections.Counter) else len(value)


def compare(db, agent):
    counts, mismatched, sources = collections.Counter(), collections.Counter(), []
    for source, path, fingerprint in db.execute('SELECT id,path,fingerprint FROM sources WHERE agent=?', (agent,)).fetchall():
        if not AGENTS[agent].SOURCE.search(path):
            continue
        path = Path(path)
        if not path.is_file():
            counts['sources_gone'] += 1
            continue
        info = path.stat()
        if fingerprint.split('/')[0] != f'{info.st_size}:{info.st_mtime_ns}':
            counts['sources_not_captured_or_changed_since'] += 1
            continue
        sources.append((source, path))
    with ProcessPoolExecutor() as pool:
        for (source, _), want in zip(sources, pool.map(AGENTS[agent].recompute, [p for _, p in sources], chunksize=8)):
            counts.update(want.pop('counts', {}))
            if not want:
                continue
            got = stored(db, source)
            if 'owners' in want:
                got['owners'] = {key: got['owners'].get(key) for key in want['owners']}
            counts['sessions'] += 1
            for fact, value in want.items():
                counts['output_tokens' if fact == 'usage' else fact] += size(fact, value)
                mismatched[fact] += value != got[fact]
    return counts, mismatched


def main():
    agents = sys.argv[1:] or list(AGENTS)
    if unknown := set(agents) - set(AGENTS):
        raise SystemExit(f'no audit for {", ".join(sorted(unknown))}; expected {", ".join(AGENTS)}')
    data = Path(os.environ.get('ASX_DATA_DIR', str(Path.home() / '.asx-dev')))
    db = sqlite3.connect((data / 'asx.db').resolve().as_uri() + '?mode=ro', uri=True)
    failed = False
    for agent in agents:
        counts, mismatched = compare(db, agent)
        failed |= any(mismatched.values())
        print(agent, json.dumps(dict(counts=counts, mismatched_sessions=mismatched), indent=2, sort_keys=True))
        if not counts['sessions']:
            print(f'{agent}: nothing compared')
            failed |= bool(sys.argv[1:])
    if failed:
        raise SystemExit(1)


if __name__ == '__main__':
    main()
