"""Read-only Claude audit, invoked only through dev-real-claude-audit.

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
    usage, hashes, inputs = {}, {}, {}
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
        origins.update(audit.origins)
    summary = dict(counts=counts, record_types=types, queued_origins=origins,
                   expected_inputs=sum(len(a.prompts) for a in inputs.values()),
                   inputs_with_queued_delivery=sum(len(a.queue_turns) for a in inputs.values()))
    return summary, usage, hashes, inputs


def verify_database(database, expected_usage, expected_inputs):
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
    extra = len((set(actual_usage) | set(actual_inputs)) - set(expected_usage))
    print(json.dumps(dict(database_bytes=database.stat().st_size, usage_sessions=len(expected_usage),
        usage_rows=sum(map(len, expected_usage.values())),
        output_tokens=sum(v[1] or 0 for s in expected_usage.values() for v in s.values()),
        mismatched_usage_sessions=usage_bad, mismatched_input_sessions=input_bad,
        actual_inputs=len(prompts), ownership_resolved=ownership_resolved,
        ownership_unresolved=sum(len(a.responses) for a in expected_inputs.values()) - ownership_resolved,
        ownership_mismatches=ownership_bad, extra_sessions=extra), sort_keys=True))
    return usage_bad == input_bad == ownership_bad == extra == 0


def main():
    mode = sys.argv[1] if len(sys.argv) > 1 else 'inspect'
    if mode not in ('inspect', 'before', 'verify'):
        raise SystemExit('expected inspect, before or verify')
    root = Path(os.environ.get('ASX_AGENT_HOME', str(Path.home()))) / '.claude'
    data = Path(os.environ.get('ASX_DATA_DIR', '.local/dev/data-real'))
    summary, usage, hashes, inputs = scan(root)
    print(json.dumps(summary, indent=2, sort_keys=True))
    snapshot = dict(metadata=metadata(root), transcripts=hashes)
    baseline = data / 'claude-before.json'
    if mode == 'before':
        data.mkdir(parents=True, exist_ok=True)
        baseline.write_text(json.dumps(snapshot, sort_keys=True))
        print('agent snapshot saved (hashed paths only)')
    elif mode == 'verify':
        same = json.loads(baseline.read_text()) == snapshot
        print('agent_metadata_and_transcripts_unchanged=' + str(same).lower())
        matched = verify_database(data / 'asx.db', usage, inputs)
        if not same or not matched:
            raise SystemExit(1)


if __name__ == '__main__':
    main()
