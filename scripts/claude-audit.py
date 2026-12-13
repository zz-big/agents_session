"""Read-only Claude audit, invoked only through dev-claude-audit.

Compare response tokens, ordered user inputs and response ownership independently
from the Go parser. Print aggregates only; paths and native identities stay local.
Only transcript bodies are read; other agent files are stat'ed, not opened.
"""
import collections
import hashlib
import json
import os
from pathlib import Path
import sqlite3
import stat
import sys


def sources(root):
    projects = root / 'projects'
    paths = list(projects.glob('*/*.jsonl'))
    paths.extend(projects.glob('*/*/subagents/agent-*.jsonl'))
    return sorted(p for p in paths if p.is_file() and not p.is_symlink())


def identity(root, path):
    parts = path.relative_to(root / 'projects').parts
    if len(parts) == 4:
        return parts[1] + '/' + path.stem
    return path.stem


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


def prompt_text(content):
    if isinstance(content, str):
        original, images = content, 0
    elif isinstance(content, list):
        blocks = [b for b in content if isinstance(b, dict)]
        if any(b.get('type') == 'tool_result' for b in blocks):
            return None
        original = '\n'.join(b.get('text', '') for b in blocks if b.get('type') == 'text')
        images = sum(b.get('type') == 'image' for b in blocks)
    else:
        return None
    text = original.lstrip('\ufeff \t\r\n')
    stripped = False
    while text.startswith('<system-reminder>'):
        end = text.find('</system-reminder>')
        if end < 0:
            return None
        text = text[end + len('</system-reminder>'):].lstrip('\ufeff \t\r\n')
        stripped = True
    prefixes = ('<local-command-', '<task-notification>', '<cross-session-message',
                '[Request interrupted', 'This session is being continued', 'Stop hook feedback:')
    if text.startswith(prefixes):
        return None
    text = text if stripped else original
    if images:
        text = '\n'.join(([text] if text else []) + ['[image]'] * images)
    return text if text.strip() else None


class InputAudit:
    """A full-file identity ledger and raw parent graph, with no stored bodies.

    Ownership is found by walking parentUuid from the FIRST record of each
    response to its input ancestor. This is deliberately different from the
    incremental parser's persistent routing maps. Unresolved ancestry is counted,
    not guessed from the latest input.
    """
    def __init__(self):
        self.aliases = {}
        self.input_owners = {}
        self.prompts = []
        self.queue_turns = set()
        self.parents = {}
        self.responses = {}
        self.origins = collections.Counter()

    def observe(self, record, child, offset):
        if not child and record.get('isSidechain'):
            return
        uid = record.get('uuid')
        if uid:
            self.parents[uid] = record.get('parentUuid')
        if record.get('type') == 'assistant':
            mid = (record.get('message') or {}).get('id')
            if mid:
                self.responses.setdefault(mid, record.get('parentUuid'))
            return
        queued = record.get('type') == 'attachment'
        attachment = record.get('attachment') or {}
        if queued and (not isinstance(attachment, dict) or attachment.get('type') != 'queued_command'):
            return
        if record.get('type') not in ('user', 'attachment'):
            return
        origin = record.get('origin') or {}
        if queued:
            origin = attachment.get('origin') or origin
            self.origins[str(origin.get('kind'))] += 1
        kind = origin.get('kind')
        if (record.get('isMeta') or record.get('isCompactSummary') or record.get('isVisibleInTranscriptOnly')
                or (not child and record.get('isSidechain')) or kind == 'peer'
                or (queued and (attachment.get('isMeta') or kind not in (None, '', 'human')))):
            return
        content = attachment.get('prompt') if queued else (record.get('message') or {}).get('content')
        text = prompt_text(content)
        if text is None:
            return
        keys = [('uuid', uid), ('prompt', record.get('promptId')), ('delivery', record.get('deliveryId'))]
        if queued:
            keys.extend([('uuid', attachment.get('source_uuid')), ('delivery', attachment.get('delivery_id'))])
        keys = [k for k in keys if k[1]] or [('offset', offset)]
        existing = {self.aliases[k] for k in keys if k in self.aliases}
        if len(existing) > 1:
            raise ValueError('contradictory native input identities in audit')
        seq = next(iter(existing)) if existing else len(self.prompts)
        if not existing:
            self.prompts.append(hashlib.sha256(text.encode()).digest())
        for key in keys:
            self.aliases[key] = seq
            if key[0] == 'uuid':
                self.input_owners[key[1]] = seq
        if queued:
            self.queue_turns.add(seq)
        return seq

    def owners(self):
        result = {}
        for mid, parent in self.responses.items():
            visited = set()
            while parent and parent not in visited:
                if parent in self.input_owners:
                    result[mid] = self.input_owners[parent]
                    break
                visited.add(parent)
                parent = self.parents.get(parent)
        return result


def scan(root):
    counts, types, origins = (collections.Counter() for _ in range(3))
    usage, hashes, inputs, mtimes = {}, {}, {}, {}
    for path in sources(root):
        child = len(path.relative_to(root / 'projects').parts) == 4
        counts['child_files' if child else 'main_files'] += 1
        responses = {}
        audit = InputAudit()
        file_hash = hashlib.sha256()
        offset = 0
        with path.open('rb') as source:
            for line in source:
                file_hash.update(line)
                position, offset = offset, offset + len(line)
                if not line.endswith(b'\n'):
                    counts['partial_lines'] += 1
                    continue
                try:
                    r = json.loads(line)
                    if not isinstance(r, dict):
                        raise ValueError()
                except (ValueError, UnicodeError):
                    counts['malformed_lines'] += 1
                    continue
                types[r.get('type', '')] += 1
                audit.observe(r, child, position)
                if r.get('type') == 'assistant' and (child or not r.get('isSidechain')):
                    message = r.get('message') or {}
                    if message.get('id'):
                        values = message.get('usage') or {}
                        responses[message['id']] = tuple(values.get(k) for k in
                            ('input_tokens', 'output_tokens', 'cache_read_input_tokens', 'cache_creation_input_tokens'))
        key = hashlib.sha256(str(path.relative_to(root)).encode()).hexdigest()
        hashes[key] = file_hash.hexdigest()
        session = identity(root, path)
        usage[session], inputs[session] = responses, audit
        mtimes[session] = path.stat().st_mtime_ns
        origins.update(audit.origins)
    summary = dict(counts=counts, record_types=types, queued_origins=origins,
                   expected_inputs=sum(len(a.prompts) for a in inputs.values()),
                   inputs_with_queued_delivery=sum(len(a.queue_turns) for a in inputs.values()))
    return summary, usage, hashes, inputs, mtimes


REACH_BUCKETS = ((0, '0'), (1, '1'), (2, '2'), (4, '3-4'), (9, '5-9'), (49, '10-49'))


def reach(root):
    """How many turns back the parser's identity lookups reach.

    The cursor keeps record, response, block, call and input identities for
    every turn. For each record this replays the lookups the parser makes and
    counts how far behind the latest input the referenced turn is, so a
    retention window for those maps can be chosen from data rather than guessed.
    A record's turn is the turn of its parent when known, else the latest input.
    """
    hist = collections.defaultdict(collections.Counter)
    for path in sources(root):
        child = len(path.relative_to(root / 'projects').parts) == 4
        audit, current = InputAudit(), -1
        turns = {kind: {} for kind in ('record', 'response', 'block', 'call', 'input')}

        def look(kind, key):
            if key and key in turns[kind] and current >= 0:
                d = current - turns[kind][key]
                hist[kind][next((label for limit, label in REACH_BUCKETS if d <= limit), '50+')] += 1
                return turns[kind][key]
            return None
        offset = 0
        with path.open('rb') as source:
            for line in source:
                position, offset = offset, offset + len(line)
                try:
                    r = json.loads(line)
                except (ValueError, UnicodeError):
                    continue
                if not isinstance(r, dict) or (not child and r.get('isSidechain')):
                    continue
                uid, message = r.get('uuid'), r.get('message') if isinstance(r.get('message'), dict) else {}
                attachment = r.get('attachment') if isinstance(r.get('attachment'), dict) else {}
                for key in (uid, r.get('promptId'), attachment.get('source_uuid')):
                    look('input', key)
                parent_turn = look('record', r.get('parentUuid'))
                seq = audit.observe(r, child, position)
                if seq is not None:
                    current = max(current, seq)
                turn = seq if seq is not None else parent_turn if parent_turn is not None else current
                if r.get('type') == 'assistant':
                    mid = message.get('id')
                    owner = look('response', mid)
                    turn = owner if owner is not None else turn
                    turns['response'].setdefault(mid, turn) if mid else None
                    content = message.get('content') if isinstance(message.get('content'), list) else []
                    for i, b in enumerate(content):
                        if not isinstance(b, dict):
                            continue
                        key = (mid, r.get('apiBlockIndex'), i) if mid else (uid, i)
                        look('block', key)
                        turns['block'].setdefault(key, turn)
                        if b.get('type') == 'tool_use' and b.get('id'):
                            turns['call'].setdefault(b['id'], turn)
                elif isinstance(message.get('content'), list):
                    for b in message['content']:
                        if isinstance(b, dict) and b.get('type') == 'tool_result':
                            look('call', b.get('tool_use_id'))
                if uid:
                    turns['record'].setdefault(uid, turn)
                if seq is not None:
                    for key in (uid, r.get('promptId'), attachment.get('source_uuid')):
                        if key:
                            turns['input'].setdefault(key, seq)
    order = [label for _, label in REACH_BUCKETS] + ['50+']
    print(json.dumps({kind: {label: c[label] for label in order} for kind, c in sorted(hist.items())}, indent=2))


def verify_database(root, database, expected_usage, expected_inputs, mtimes):
    # A transcript written after the last database commit (an agent still
    # running, such as the one driving this audit) cannot match yet. Such
    # sessions are counted separately instead of as mismatches.
    # Only transcripts the database captured are comparable: sessions outside
    # the selected projects are not captured, and captured sessions whose
    # transcript the agent has since deleted are retained without a source.
    with sqlite3.connect(database.resolve().as_uri() + '?mode=ro', uri=True) as db:
        paths = [Path(p) for (p,) in db.execute('SELECT path FROM sources WHERE agent=?', ('claudecode',))]
    projects = root / 'projects'
    captured = {identity(root, p) for p in paths if p.is_file() and p.is_relative_to(projects)}
    not_selected = len(set(expected_usage) - captured)
    expected_usage = {s: v for s, v in expected_usage.items() if s in captured}
    expected_inputs = {s: v for s, v in expected_inputs.items() if s in captured}
    committed = max(p.stat().st_mtime_ns for p in (database, database.with_name(database.name + '-wal')) if p.exists())
    live = {s for s, m in mtimes.items() if m > committed}
    expected_usage = {s: v for s, v in expected_usage.items() if s not in live}
    expected_inputs = {s: v for s, v in expected_inputs.items() if s not in live}
    # URI mode=ro cannot create or modify the derived database.
    with sqlite3.connect(database.resolve().as_uri() + '?mode=ro', uri=True) as db:
        rows = db.execute('SELECT session,key,input,output,cache_read,cache_write,turn FROM usage WHERE agent=?', ('claudecode',)).fetchall()
        prompts = db.execute('SELECT session,turn,text FROM items WHERE agent=? AND kind=? ORDER BY session,turn,seq', ('claudecode', 'user_message')).fetchall()
    actual_usage, actual_turns = (collections.defaultdict(dict) for _ in range(2))
    for session, key, *tokens, turn in rows:
        actual_usage[session][key] = tuple(tokens)
        actual_turns[session][key] = turn
    actual_inputs = collections.defaultdict(list)
    input_turns = collections.defaultdict(list)
    for session, turn, text in prompts:
        input_turns[session].append(turn)
        actual_inputs[session].append(hashlib.sha256((text or '').encode()).digest())
    usage_bad = sum(actual_usage.get(s, {}) != values for s, values in expected_usage.items())
    input_bad = sum(actual_inputs.get(s, []) != audit.prompts for s, audit in expected_inputs.items())
    ownership_bad = ownership_resolved = 0
    for session, audit in expected_inputs.items():
        owners = audit.owners()
        ownership_resolved += len(owners)
        ownership_bad += sum(index >= len(input_turns[session]) or actual_turns[session].get(key) != input_turns[session][index]
                             for key, index in owners.items())
    on_disk = set(expected_usage) | live
    retained = {s for s in set(actual_usage) | set(actual_inputs) if s.split('/')[0] not in on_disk and s not in on_disk}
    extra = len((set(actual_usage) | set(actual_inputs)) - on_disk - retained)
    print(json.dumps(dict(database_bytes=database.stat().st_size, usage_sessions=len(expected_usage),
        sessions_written_after_capture=len(live),
        usage_rows=sum(map(len, expected_usage.values())),
        output_tokens=sum(v[1] or 0 for s in expected_usage.values() for v in s.values()),
        mismatched_usage_sessions=usage_bad, mismatched_input_sessions=input_bad,
        actual_inputs=sum(len(actual_inputs[s]) for s in expected_inputs), ownership_resolved=ownership_resolved,
        ownership_unresolved=sum(len(a.responses) for a in expected_inputs.values()) - ownership_resolved,
        ownership_mismatches=ownership_bad, extra_sessions=extra,
        not_selected_sessions=not_selected, retained_without_transcript=len(retained)), sort_keys=True))
    return usage_bad == input_bad == ownership_bad == extra == 0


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
    mode = sys.argv[1] if len(sys.argv) > 1 else 'inspect'
    if mode not in ('inspect', 'before', 'verify', 'reach', 'duplicates'):
        raise SystemExit('expected inspect, before, verify, reach or duplicates')
    root = Path(os.environ.get('ASX_AGENT_HOME', str(Path.home()))) / '.claude'
    if mode == 'reach':
        reach(root)
        return
    if mode == 'duplicates':
        duplicates(root)
        return
    data = Path(os.environ.get('ASX_DATA_DIR', str(Path.home() / '.asx-dev')))
    summary, usage, hashes, inputs, mtimes = scan(root)
    print(json.dumps(summary, indent=2, sort_keys=True))
    snapshot = dict(metadata=metadata(root), transcripts=hashes)
    baseline = data / 'claude-before.json'
    if mode == 'before':
        data.mkdir(parents=True, exist_ok=True)
        baseline.write_text(json.dumps(snapshot, sort_keys=True))
        print('agent snapshot saved (hashed paths only)')
    elif mode == 'verify':
        before = json.loads(baseline.read_text())
        same = before == snapshot
        print('agent_metadata_and_transcripts_unchanged=' + str(same).lower())
        if not same:
            # A running agent changes its own files; print how many changed so
            # the report can attribute them, without naming any path.
            def changed(old, new):
                return sum(old.get(k) != new.get(k) for k in set(old) | set(new))
            print(json.dumps(dict(changed_paths=changed(before['metadata'], snapshot['metadata']),
                                  changed_transcripts=changed(before['transcripts'], snapshot['transcripts']))))
        matched = verify_database(root, data / 'asx.db', usage, inputs, mtimes)
        if not same or not matched:
            raise SystemExit(1)


if __name__ == '__main__':
    main()
