"""Claude Code: response tokens, ordered user inputs, and which input each
response answers, found by walking parentUuid instead of asx's routing tables."""
import re

from records import records

SOURCE = re.compile(r'\.jsonl$')
TOKENS = ('input_tokens', 'output_tokens', 'cache_read_input_tokens', 'cache_creation_input_tokens')


def command_text(text):
    def tagged(tag):
        found = re.search(f'<{tag}>(.*?)</{tag}>', text, re.S)
        return found.group(1).strip() if found else ''
    return ' '.join(filter(None, (tagged('command-name'), tagged('command-args')))) if tagged('command-name') else None


def prompt_of(content):
    """The stored form of an input: its text and how many attachments it carries."""
    if isinstance(content, str):
        original, attached = content, 0
    elif isinstance(content, list):
        blocks = [b for b in content if isinstance(b, dict)]
        if any(b.get('type') == 'tool_result' for b in blocks):
            return None
        original = '\n'.join(b.get('text', '') for b in blocks if b.get('type') == 'text')
        attached = sum(b.get('type') in ('image', 'document') for b in blocks)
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
    if text.startswith(('<command-name>', '<command-message>')):
        text = command_text(text)
        if text is None:
            return None
    elif not text:
        text = ''
    elif not stripped:
        text = original
    return (text, attached) if text or attached else None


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
        self.parents = {}
        self.responses = {}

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
        kind = origin.get('kind')
        if (record.get('isMeta') or record.get('isCompactSummary') or record.get('isVisibleInTranscriptOnly')
                or (not child and record.get('isSidechain')) or kind == 'peer'
                or (queued and (attachment.get('isMeta') or kind not in (None, '', 'human')))):
            return
        content = attachment.get('prompt') if queued else (record.get('message') or {}).get('content')
        prompt = prompt_of(content)
        if prompt is None:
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
            self.prompts.append(prompt)
        for key in keys:
            self.aliases[key] = seq
            if key[0] == 'uuid':
                self.input_owners[key[1]] = seq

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


def recompute(path):
    child = '/subagents/' in str(path)
    audit, responses = InputAudit(), {}
    for position, r in enumerate(records(path)):
        audit.observe(r, child, position)
        message = r.get('message') or {}
        if r.get('type') == 'assistant' and (child or not r.get('isSidechain')) and message.get('id'):
            responses[message['id']] = tuple((message.get('usage') or {}).get(k) for k in TOKENS)
    owners = audit.owners()
    return dict(parents={path.parent.parent.name} if child else set(), inputs=[text for text, _ in audit.prompts], attached=[n for _, n in audit.prompts], responses=responses, owners=owners,
                counts=dict(responses_without_a_traceable_input=len(audit.responses) - len(owners)))
