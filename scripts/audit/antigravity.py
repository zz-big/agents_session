"""Antigravity: tokens and the success of tools are taken from the steps in its
conversation database, not from the transcript asx reads. The database is
opened as a copy, because opening it in place would write beside it."""
from collections import Counter
from pathlib import Path
import re
import shutil
import sqlite3
import tempfile

from records import records

SOURCE = re.compile(r'/\.system_generated/logs/transcript_full\.jsonl$')
REQUEST = re.compile(r'\A<USER_REQUEST>\n(.*)\n</USER_REQUEST>', re.S)
TOOL, FAILED = 132, 7
USAGE, COMPACTION_USAGE = (9,), (28, 2)
INPUT, OUTPUT, CACHE_READ = 2, 3, 5


def copied(source, folder):
    for path in (source, source.with_name(source.name + '-wal')):
        if path.exists():
            shutil.copyfile(path, folder / path.name)
    return sqlite3.connect(folder / source.name)


def varint(data, i):
    shift = value = 0
    while True:
        byte = data[i]
        value |= (byte & 127) << shift
        i, shift = i + 1, shift + 7
        if byte < 128:
            return value, i


def message(data):
    """Protobuf fields by number; the last value of each wins."""
    fields, i = {}, 0
    while i < len(data):
        tag, i = varint(data, i)
        wire = tag & 7
        if wire == 0:
            value, i = varint(data, i)
        else:
            length, i = varint(data, i) if wire == 2 else ({1: 8, 5: 4}[wire], i)
            value, i = data[i:i + length], i + length
        fields[tag >> 3] = value
    return fields


def tokens(metadata, path):
    for field in path:
        metadata = message(metadata).get(field)
        if metadata is None:
            return None
    used = message(metadata)
    return used.get(INPUT, 0), used.get(OUTPUT, 0), used.get(CACHE_READ, 0), None


def recompute(path):
    want = dict(inputs=[], answers=Counter(), reasoning=Counter(), tools=Counter(), results=Counter(), responses={})
    root, session = path.parents[4], path.parents[2].name
    with tempfile.TemporaryDirectory() as folder:
        db = copied(root / 'conversations' / f'{session}.db', Path(folder))
        steps = {i: (kind, status, meta) for i, kind, status, meta in db.execute('SELECT idx,step_type,status,metadata FROM steps')}
        db.close()
        db = copied(root / 'conversation_summaries.db', Path(folder))
        want['parents'] = {p for (p,) in db.execute('SELECT parent_conversation_id FROM conversation_summaries WHERE conversation_id=?', (session,)) if p}
        db.close()
    waiting = []
    for r in records(path):
        step, kind = r.get('step_index'), r.get('type')
        if kind == 'USER_INPUT':
            tagged = REQUEST.match(r['content'])
            want['inputs'].append(tagged[1] if tagged else r['content'])
        elif kind == 'PLANNER_RESPONSE':
            waiting = [f'{step}/{i}' for i in range(len(r.get('tool_calls') or []))]
            want['tools'].update(waiting)
            for fact, field in (('answers', 'content'), ('reasoning', 'thinking')):
                if r.get(field):
                    want[fact][r[field]] += 1
        if kind in ('PLANNER_RESPONSE', 'CHECKPOINT'):
            want['responses'][str(step)] = tokens(steps[step][2], USAGE if kind == 'PLANNER_RESPONSE' else COMPACTION_USAGE)
        elif steps[step][0] == TOOL:
            want['results'][waiting.pop(0), steps[step][1] != FAILED] += 1
    return want
