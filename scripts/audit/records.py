"""Reading the JSON-lines records agents write."""
import json
import subprocess


def lines(path):
    if path.suffix not in ('.zst', '.zstd'):
        with path.open('rb') as f:
            yield from f
        return
    with subprocess.Popen(['zstd', '-dcq', str(path)], stdout=subprocess.PIPE) as p:
        yield from p.stdout
    if p.returncode:
        raise RuntimeError('zstd failed')


def records(path):
    """Complete lines that hold an object; make dev-check reports the others."""
    for line in lines(path):
        if not line.endswith(b'\n'):
            return
        try:
            r = json.loads(line)
        except ValueError:
            continue
        if isinstance(r, dict):
            yield r


def texts(content, separator='\n'):
    if isinstance(content, str):
        return content
    return separator.join(c['text'] for c in content or [] if isinstance(c, dict) and c.get('text'))


def numbers(usage, keys):
    return tuple((usage or {}).get(k) or 0 for k in keys)


def add(a, b, sign=1):
    return tuple(x + sign * y for x, y in zip(a, b))
