"""Read-only OpenCode schema audit, invoked only through dev-opencode-audit.

Copy the database and its WAL into the dev data directory, open only the copy,
and print schema facts and aggregates: table and column names, row counts, JSON
key paths with value types, and short enum values of type-like keys. Never prints
row text, paths or identifiers. Tables that may hold credentials are listed by
name only and never read. The agent files are only read; their size and
modification time are compared before and after.
"""
import collections
import json
import os
from pathlib import Path
import re
import shutil
import sqlite3
import sys

SKIP = re.compile(r'credential|account|auth|token|secret|key', re.I)
ENUM_KEYS = {'type', 'role', 'status', 'kind', 'state', 'reason', 'finish', 'mode', 'agent', 'providerID', 'modelID'}
ENUM_VALUE = re.compile(r'^[A-Za-z0-9_.:/-]{1,40}$')
ROW_LIMIT = 200000
ENUM_COLUMNS = {'type', 'status', 'kind', 'idle_outcome', 'strategy', 'delivery', 'vcs', 'version', 'agent'}


def database():
    base = os.environ.get('XDG_DATA_HOME') or str(Path.home() / '.local' / 'share')
    return Path(base) / 'opencode' / 'opencode.db'


def stats(db):
    out = {}
    for suffix in ('', '-wal', '-shm'):
        p = Path(str(db) + suffix)
        if p.exists():
            info = p.stat()
            out[suffix or 'db'] = (info.st_size, info.st_mtime_ns)
    return out


def snapshot(db, target):
    for _ in range(5):
        before = stats(db)
        target.mkdir(parents=True, exist_ok=True)
        copy = target / 'opencode.db'
        for suffix in ('', '-wal'):
            src = Path(str(db) + suffix)
            dst = Path(str(copy) + suffix)
            if dst.exists():
                dst.unlink()
            if src.exists():
                with open(src, 'rb') as r, open(dst, 'wb') as w:
                    shutil.copyfileobj(r, w)
        if stats(db) == before:
            return copy, before
    sys.exit('database kept changing while copying; close OpenCode and retry')


def json_shape(value, prefix, keys, enums, depth=0):
    if isinstance(value, dict):
        for k, v in value.items():
            path = prefix + '.' + k if prefix else k
            keys[(path, type(v).__name__)] += 1
            if k in ENUM_KEYS and isinstance(v, str) and ENUM_VALUE.match(v):
                enums[path][v] += 1
            if depth < 2:
                json_shape(v, path, keys, enums, depth + 1)
    elif isinstance(value, list) and value and depth < 2:
        for v in value[:20]:
            json_shape(v, prefix + '[]', keys, enums, depth + 1)


def audit_table(con, name):
    cols = con.execute(f'PRAGMA table_info("{name}")').fetchall()
    print(f'\n## {name}')
    print('columns:', ', '.join(f'{c[1]} {c[2] or "?"}{" pk" if c[5] else ""}{" notnull" if c[3] else ""}' for c in cols))
    for fk in con.execute(f'PRAGMA foreign_key_list("{name}")').fetchall():
        print(f'foreign key: {fk[3]} -> {fk[2]}.{fk[4]}')
    for idx in con.execute(f'PRAGMA index_list("{name}")').fetchall():
        parts = [r[2] for r in con.execute(f'PRAGMA index_info("{idx[1]}")').fetchall()]
        print(f'index: ({", ".join(str(p) for p in parts)}){" unique" if idx[2] else ""}')
    count = con.execute(f'SELECT count(*) FROM "{name}"').fetchone()[0]
    print('rows:', count)
    names = [c[1] for c in cols]
    if 'time_created' in names and 'time_updated' in names:
        updated = con.execute(f'SELECT count(*) FROM "{name}" WHERE time_updated <> time_created').fetchone()[0]
        print('rows updated after creation:', updated)
        lo, hi = con.execute(f'SELECT min(time_updated), max(time_updated) FROM "{name}"').fetchone()
        print('time_updated magnitude:', len(str(lo)) if lo is not None else None, 'digits')
    for c in cols:
        col = c[1]
        nonnull = con.execute(f'SELECT count(*) FROM "{name}" WHERE "{col}" IS NOT NULL').fetchone()[0]
        distinct = con.execute(f'SELECT count(DISTINCT "{col}") FROM "{name}"').fetchone()[0]
        line = f'  {col}: non-null {nonnull}, distinct {distinct}'
        if col in ENUM_COLUMNS and 0 < distinct <= 20:
            values = con.execute(f'SELECT "{col}", count(*) FROM "{name}" WHERE "{col}" IS NOT NULL GROUP BY 1 ORDER BY 2 DESC').fetchall()
            if all(isinstance(v, str) and ENUM_VALUE.match(v) for v, _ in values):
                line += ', values ' + ', '.join(f'{v}={n}' for v, n in values)
        if (c[2] or '').upper() in ('TEXT', '', 'JSON', 'BLOB'):
            keys, enums = collections.Counter(), collections.defaultdict(collections.Counter)
            objects = 0
            for (v,) in con.execute(f'SELECT "{col}" FROM "{name}" WHERE "{col}" IS NOT NULL LIMIT {ROW_LIMIT}'):
                if isinstance(v, bytes):
                    continue
                if isinstance(v, str) and v[:1] in '{[':
                    try:
                        parsed = json.loads(v)
                    except ValueError:
                        continue
                    objects += 1
                    json_shape(parsed, '', keys, enums)
            if objects:
                line += f', json {objects}'
                print(line)
                for (path, typ), n in sorted(keys.items()):
                    print(f'    {path} ({typ}): {n}')
                for path, values in sorted(enums.items()):
                    if len(values) <= 40:
                        print(f'    values of {path}: ' + ', '.join(f'{v}={n}' for v, n in values.most_common()))
                continue
        print(line)
    if 'type' in names and 'data' in names:
        by_type = collections.defaultdict(collections.Counter)
        for typ, v in con.execute(f'SELECT type, data FROM "{name}" LIMIT {ROW_LIMIT}'):
            if not (isinstance(typ, str) and ENUM_VALUE.match(typ)):
                continue
            try:
                parsed = json.loads(v)
            except (TypeError, ValueError):
                continue
            keys, enums = collections.Counter(), collections.defaultdict(collections.Counter)
            json_shape(parsed, '', keys, enums)
            by_type[typ]['rows'] += 1
            for (path, kind) in keys:
                by_type[typ][f'{path} ({kind})'] += 1
        for typ, keys in sorted(by_type.items()):
            print(f'  data keys when type={typ} ({keys.pop("rows")} rows): ' + ', '.join(f'{k}={n}' for k, n in sorted(keys.items())))
    if name == 'session_message':
        orders = con.execute('SELECT session_id, type FROM session_message ORDER BY session_id, seq').fetchall()
        sequences = collections.Counter()
        current, run = None, []
        for sid, typ in orders + [(None, None)]:
            if sid != current and run:
                sequences[' '.join(run[:12]) + (' ...' if len(run) > 12 else '')] += 1
                run = []
            current = sid
            if typ:
                run.append(typ)
        print('  type order per session (first 12):')
        for seq, n in sequences.most_common(20):
            print(f'    {n}x {seq}')


def main():
    db = database()
    if not db.exists():
        sys.exit('no OpenCode database')
    data = Path(os.environ.get('ASX_DATA_DIR', str(Path.home() / '.asx-dev'))) / 'opencode-audit'
    copy, before = snapshot(db, data)
    try:
        print('files:', ', '.join(f'{k} {v[0]} bytes' for k, v in sorted(before.items())))
        with open(copy, 'rb') as f:
            header = f.read(100)
        print('journal mode:', 'wal' if header[18:20] == b'\x02\x02' else 'rollback')
        con = sqlite3.connect(f'file:{copy}?mode=ro', uri=True)
        tables = [r[0] for r in con.execute("SELECT name FROM sqlite_master WHERE type='table' ORDER BY name")]
        skipped = [t for t in tables if SKIP.search(t)]
        print('tables:', ', '.join(tables))
        print('not read:', ', '.join(skipped) or '-')
        for t in tables:
            if t not in skipped and not t.startswith('sqlite_'):
                audit_table(con, t)
        con.close()
    finally:
        shutil.rmtree(data, ignore_errors=True)
    if stats(db) != before:
        print('\nnote: OpenCode wrote to its database during the audit (its own activity)')


main()
