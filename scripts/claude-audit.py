"""Read-only checks of Claude Code's own files, invoked only through dev-claude-audit.

before and verify show that nothing in ~/.claude changed between the two runs;
duplicates compares transcripts that share a name. Prints aggregates only; paths
and native identities stay local. make dev-audit compares sessions with the database.
"""
import collections
import hashlib
import json
import os
from pathlib import Path
import stat
import sys


def transcripts(root):
    projects = root / 'projects'
    paths = [*projects.glob('*/*.jsonl'), *projects.glob('*/*/subagents/agent-*.jsonl')]
    return [p for p in paths if p.is_file() and not p.is_symlink()]


def snapshot(root):
    hashes = {}
    for path in transcripts(root):
        with path.open('rb') as f:
            hashes[hashlib.sha256(str(path.relative_to(root)).encode()).hexdigest()] = hashlib.file_digest(f, 'sha256').hexdigest()
    return dict(metadata=metadata(root), transcripts=hashes)


def metadata(root):
    result = {}
    if not root.exists():
        return result
    for directory, dirs, files in os.walk(root, followlinks=False):
        for name in ['.'] + dirs + files:
            path = Path(directory) / name
            info = path.lstat()
            key = hashlib.sha256(str(path.relative_to(root)).encode()).hexdigest()
            result[key] = [stat.S_IMODE(info.st_mode), info.st_size, info.st_mtime_ns]
    return result


def records(path):
    out = []
    with path.open('rb') as f:
        for line in f:
            if not line.endswith(b'\n'):
                break
            try:
                r = json.loads(line)
            except ValueError:
                continue
            if isinstance(r, dict):
                out.append(r)
    return out


def share_bucket(shared, total):
    if total == 0:
        return 'empty'
    if shared == 0:
        return 'none'
    if shared == total:
        return 'all'
    return 'most' if shared * 2 >= total else 'some'


def duplicates(root):
    """Same-named main transcripts in several project directories.

    For each pair of files sharing a name, ordered by modification time, report
    only booleans and buckets: whether the newer file begins with every record
    of the older one, how much of the older file it shares, and whether the
    older file kept growing after the copy started. No paths, IDs or text.
    """
    groups = collections.defaultdict(list)
    for path in (root / 'projects').glob('*/*.jsonl'):
        if path.is_file() and not path.is_symlink():
            groups[path.name].append(path)
    groups = {name: paths for name, paths in groups.items() if len(paths) > 1}
    facts = collections.Counter()
    sizes = collections.Counter(len(paths) for paths in groups.values())
    first_types = collections.Counter()
    for paths in groups.values():
        paths.sort(key=lambda p: p.stat().st_mtime_ns)
        loaded = [records(p) for p in paths]
        for old, new in zip(loaded, loaded[1:]):
            old_ids = [r['uuid'] for r in old if r.get('uuid')]
            new_ids = [r['uuid'] for r in new if r.get('uuid')]
            new_set, old_set = set(new_ids), set(old_ids)
            shared = sum(1 for u in old_ids if u in new_set)
            facts['pairs'] += 1
            facts['older_without_uuid_records'] += sum(1 for r in old if not r.get('uuid'))
            facts['newer_without_uuid_records'] += sum(1 for r in new if not r.get('uuid'))
            facts['newer_begins_with_all_older_records=' + str(new_ids[:len(old_ids)] == old_ids).lower()] += 1
            facts['older_records_in_newer=' + share_bucket(shared, len(old_ids))] += 1
            facts['newer_has_records_not_in_older=' + str(bool(new_set - old_set)).lower()] += 1
            same_session = {r.get('sessionId') for r in old if r.get('sessionId')} == {r.get('sessionId') for r in new if r.get('sessionId')}
            facts['same_session_id_values=' + str(same_session).lower()] += 1
            cwd = lambda rs: next((r['cwd'] for r in rs if r.get('cwd')), None)
            facts['first_cwd_differs=' + str(cwd(old) != cwd(new)).lower()] += 1
            facts['last_cwd_differs=' + str(cwd(old[::-1]) != cwd(new[::-1])).lower()] += 1
            copied_at = min((r.get('timestamp', '') for r in new if r.get('uuid') and r['uuid'] not in old_set), default='')
            last_old = max((r.get('timestamp', '') for r in old), default='')
            facts['older_grew_after_newer_started=' + str(bool(copied_at) and last_old > copied_at).lower()] += 1
            if new:
                first_types[str(new[0].get('type', ''))] += 1
    print(json.dumps(dict(groups=len(groups), files_per_group=sizes, pair_facts=facts,
                          newer_first_record_type=first_types), indent=2, sort_keys=True))


def main():
    mode = sys.argv[1] if len(sys.argv) > 1 else ''
    if mode not in ('before', 'verify', 'duplicates'):
        raise SystemExit('expected MODE=before, verify or duplicates')
    root = Path(os.environ.get('ASX_AGENT_HOME', str(Path.home()))) / '.claude'
    if mode == 'duplicates':
        duplicates(root)
        return
    data = Path(os.environ.get('ASX_DATA_DIR', str(Path.home() / '.asx-dev')))
    baseline = data / 'claude-before.json'
    now = snapshot(root)
    if mode == 'before':
        data.mkdir(parents=True, exist_ok=True)
        baseline.write_text(json.dumps(now, sort_keys=True))
        print('agent snapshot saved (hashed paths only)')
        return
    before = json.loads(baseline.read_text())
    print('agent_metadata_and_transcripts_unchanged=' + str(before == now).lower())
    if before != now:
        # A running agent changes its own files; print how many changed so
        # the report can attribute them, without naming any path.
        print(json.dumps({'changed_' + part: sum(before[part].get(k) != now[part].get(k) for k in before[part].keys() | now[part].keys())
                          for part in now}))
        raise SystemExit(1)


if __name__ == '__main__':
    main()
