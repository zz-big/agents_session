"""Read-only Codex rollout audit, invoked only through dev-real-codex-audit.

Counts how session_meta records relate to turns and file names, to check
which file owns a session id. Prints aggregates only: no paths, ids or text.
Compressed rollouts are read through `zstd -dc`; nothing is written.
"""
import collections
import json
import os
from pathlib import Path
import re
import subprocess

UUID = re.compile(r'[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}')


def rollouts(root):
    for sub in ('sessions', 'archived_sessions'):
        base = root / sub
        if base.is_dir():
            for path in base.rglob('rollout-*.jsonl*'):
                if path.is_file() and not path.is_symlink() and (path.suffix == '.jsonl' or path.name.endswith('.jsonl.zst')):
                    yield path


def lines(path):
    if path.name.endswith('.zst'):
        out = subprocess.run(['zstd', '-dc', str(path)], check=True, capture_output=True).stdout
        return out.splitlines()
    with path.open('rb') as f:
        return f.read().splitlines()


def main():
    root = Path(os.environ.get('ASX_AGENT_HOME', str(Path.home()))) / '.codex'
    c = collections.Counter()
    owners = collections.defaultdict(list)  # key -> [key == file uuid]
    own_keys = collections.Counter()  # key under the own-header rule
    field_counts = collections.Counter()  # session_meta field names only
    rel = collections.Counter()  # equalities between ids, as counts
    file_keys = collections.Counter()  # key = file name uuid, else own header
    for path in rollouts(root):
        c['files'] += 1
        names = UUID.findall(path.name)
        file_id = names[-1] if names else None
        metas_before, metas_after, key, started = [], [], None, False
        meta_fields = []
        metas = []
        for raw in lines(path):
            try:
                r = json.loads(raw)
            except ValueError:
                continue
            p = r.get('payload') or {}
            if r.get('type') == 'session_meta' and p.get('id'):
                meta_fields.append(tuple(sorted(p.keys())))
                metas.append(p)
                (metas_after if started else metas_before).append(p['id'])
                if not started:
                    key = p['id']
            elif r.get('type') == 'event_msg' and p.get('type') == 'task_started':
                started = True
        if not started:
            c['files_without_turns'] += 1
            continue
        c['files_with_turns'] += 1
        c['key_is_file_uuid' if key == file_id else 'key_differs_from_file_uuid'] += 1
        if len(set(metas_before)) > 1:
            c['several_ids_before_first_turn'] += 1
            ids = list(dict.fromkeys(metas_before))
            where = 'absent' if file_id not in ids else 'first' if ids[0] == file_id else 'last' if ids[-1] == file_id else 'middle'
            c['file_uuid_position_among_header_ids_' + where] += 1
            c['header_ids_total'] += len(ids)
        if metas_after:
            c['meta_after_first_turn'] += 1
            c['meta_after_first_turn_same_id' if set(metas_after) == {key} else 'meta_after_first_turn_other_id'] += 1
        owners[key].append(key == file_id)
        ids = list(dict.fromkeys(metas_before))
        own = file_id if file_id in ids else ids[0] if ids else None
        own_keys[own] += 1
        file_keys[file_id or own] += 1
        if len(ids) == 1 and key != file_id:
            c['single_header_not_file_uuid_' + ('name_has_uuid' if file_id else 'name_without_uuid')] += 1
            for f in sorted(set(k for keys in meta_fields for k in keys)):
                field_counts['single_differs:' + f] += 1
            m = metas[0]
            rel['single_differs: id==file'] += m.get('id') == file_id
            rel['single_differs: session_id==file'] += m.get('session_id') == file_id
            rel['single_differs: session_id==id'] += m.get('session_id') == m.get('id')
            rel['single_differs: history_base present'] += 'history_base' in m
        elif len(ids) == 2:
            m, parent = metas[0], metas[1]
            rel['fork: own id==file'] += m.get('id') == file_id
            rel['fork: own session_id==parent id'] += m.get('session_id') == parent.get('id')
            rel['fork: forked_from_id==parent id'] += m.get('forked_from_id') == parent.get('id')
            rel['fork: parent_thread_id==parent id'] += m.get('parent_thread_id') == parent.get('id')
            for f in sorted(set(k for keys in meta_fields[:1] for k in keys)):
                field_counts['fork_own_header:' + f] += 1
    shared = {k: v for k, v in owners.items() if len(v) > 1}
    c['own_rule_keys_claimed_by_several_files'] = sum(n > 1 for n in own_keys.values())
    c['file_rule_keys_claimed_by_several_files'] = sum(n > 1 for n in file_keys.values())
    c['keys_claimed_by_several_files'] = len(shared)
    c['shared_keys_with_exactly_one_owning_file'] = sum(v.count(True) == 1 for v in shared.values())
    c['shared_keys_with_no_owning_file'] = sum(v.count(True) == 0 for v in shared.values())
    c.update(rel)
    print(json.dumps(c, indent=2, sort_keys=True))


if __name__ == '__main__':
    main()
