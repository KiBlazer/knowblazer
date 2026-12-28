"""Offline two-level Go function selection and constrained model replies."""
import json
import re


def _words(text):
    return set(re.findall(r'[a-z0-9]+', re.sub(r'([a-z])([A-Z])', r'\1 \2', text).lower()))


class Index:
    """Catalog keys are positive decimal strings. Bodies stay local."""

    def __init__(self, catalog, task):
        terms = _words(task)
        self.groups = {}
        for key, (path, name, body) in catalog.items():
            hits = _words(name) & terms
            score = 10 * len(hits) + min(8, len(_words(body) & terms))
            self.groups.setdefault(path, []).append((-score, int(key), name))

    def show(self, expand=()):
        lines, visible = [], set()
        for group, (path, rows) in enumerate(sorted(self.groups.items()), 1):
            ranked = sorted(rows)
            if group not in expand:
                ranked = [row for row in ranked if row[0] <= -10][:4]
            visible.update(key for _, key, _ in ranked)
            names = ' '.join(f'{key}:{name}' for _, key, name in ranked)
            lines.append(f'G{group} {path} ({len(rows)}) {names}'.rstrip())
        return '\n'.join(lines), visible


def _unique(pairs):
    if len(dict(pairs)) != len(pairs):
        raise ValueError('duplicate field')
    return dict(pairs)


def reply(text):
    text = text.strip()
    if text.startswith('```json\n') and text.endswith('\n```'):
        text = text[8:-4]
    obj = json.loads(text, object_pairs_hook=_unique)
    if not isinstance(obj, dict):
        raise ValueError('expected object')
    return obj


def selection(text, visible, groups=0):
    obj = reply(text)
    if set(obj) == {'expand'}:
        ids = obj['expand']
        allowed = range(1, groups + 1)
    else:
        if set(obj) not in ({'edit'}, {'edit', 'read'}) or not obj['edit']:
            raise ValueError('invalid selection')
        if not all(isinstance(v, list) for v in obj.values()):
            raise ValueError('expected arrays')
        ids = obj['edit'] + obj.get('read', [])
        allowed = visible
    if (not isinstance(ids, list) or not 1 <= len(ids) <= 5
            or any(type(i) is not int or i not in allowed for i in ids)
            or len(set(ids)) != len(ids)):
        raise ValueError('invalid IDs')
    return obj


class ScopeViolation(ValueError):
    """Retrying the same request cannot grant edit permission."""


def patch(text, selected, *, required=None):
    obj = reply(text)
    edits = obj.get('edits')
    if set(obj) != {'edits'} or not isinstance(edits, list) or not edits:
        raise ValueError('expected edits')
    for e in edits:
        if (not isinstance(e, dict) or set(e) != {'file', 'old', 'new'}
                or not all(isinstance(v, str) for v in e.values())
                or not e['old'].strip()):
            raise ValueError('invalid edit')
        if e['file'] not in selected:
            raise ScopeViolation('file outside edit scope')
    mandatory = set(selected if required is None else required)
    if not mandatory <= {e['file'] for e in edits}:
        raise ValueError('incomplete patch')
    return edits


def align(source, old, scopes):
    """Return an exact anchor for publish. Only continuation indentation may vary."""
    if old in source:
        return old
    lines = old.split('\n')
    if len(lines) < 2 or any(not line.strip() for line in lines):
        raise ValueError('missing multiline anchor')
    pattern = re.escape(lines[0]) + ''.join(
        r'\n[ \t]*' + re.escape(line.lstrip(' \t')) for line in lines[1:])
    matches = re.finditer('(?=(' + pattern + '))', source)
    match = next(matches, None)
    if match is None or next(matches, None) is not None:
        raise ValueError('missing or ambiguous indentation match')
    start, end = match.span(1)
    if not any(lo <= start and end <= hi for lo, hi in scopes):
        raise ValueError('outside selected function')
    # Scan from the start of the trusted, valid Go file. Consume quoted
    # strings, rune literals and line comments before looking for raw spans.
    for token in _GO_TOKENS.finditer(source):
        if token.start() >= end:
            break
        if token.end() > start and token[0].startswith(('`', '/*')):
            raise ValueError('unsafe indentation match')
    return match[1]


_GO_TOKENS = re.compile(
    r"""//[^\n]*|"(?:[^"\\\n]|\\.)*"|'(?:[^'\\\n]|\\.)*'|`[^`]*`|/\*[\s\S]*?\*/"""
)


def checked_request(ask, parse):
    """ask(retry) must count usage and omit previous replies on retry."""
    raw = ask(False)
    try:
        return parse(raw)
    except ScopeViolation:
        raise
    except ValueError:
        return parse(ask(True))


def locate(index, ask):
    """ask(listing, may_expand, retry) returns untrusted JSON text."""
    def choose(expand=()):
        listing, visible = index.show(expand)
        limit = 0 if expand else len(index.groups)
        return checked_request(
            lambda retry: ask(listing, bool(limit), retry),
            lambda raw: selection(raw, visible, limit),
        )

    pick = choose()
    return choose(pick['expand']) if 'expand' in pick else pick


def scoped_patch(text, allowed, *, required):
    """Narrow only by path. Digests and spans always come from the driver."""
    edits = patch(text, allowed, required=required)
    return {e['file']: allowed[e['file']] for e in edits}, edits


_CALL = re.compile(r'\b([A-Za-z_]\w*(?:\.\w+)?)\s*\(')
_SKIP = {'if', 'for', 'switch', 'len', 'make', 'append', 'string', 'int', 'func'}


class CallIndex(Index):
    """Lexical Go call hints. No type resolution, import inference or body export."""

    def __init__(self, catalog, task):
        super().__init__(catalog, task)
        terms = _words(task)
        for rows in self.groups.values():
            for pos, (negative, key, name) in enumerate(rows):
                body = _GO_TOKENS.sub(' ', catalog[str(key)][2])
                calls = set(_CALL.findall(body.partition('{')[2])) - _SKIP
                related = []
                for call in calls:
                    hits = _words(call) & terms
                    if hits:
                        related.append((-len(hits), call))
                if related:
                    best = sorted(related)[:3]
                    score = min(30, -12 * best[0][0])
                    rows[pos] = (negative - score, key,
                                 name + '->' + ','.join(c for _, c in best))


class BudgetStop(RuntimeError):
    """A budget stop never authorizes a partial candidate."""


class Budget:
    """One task. Enforce preflight bounds and account actual usage before parsing."""

    def __init__(self, total, patch_limit, *, max_calls=5, max_bytes=32000):
        limits = (total, patch_limit, max_calls, max_bytes)
        if any(type(n) is not int or n <= 0 for n in limits):
            raise ValueError('invalid limits')
        self.total, self.patch_limit, self.max_calls, self.max_bytes = limits
        self.used = self.patch_used = self.calls = 0
        self.stopped = False

    def request(self, phase, prompt, send):
        """send(remaining) returns (reply, total tokens including hidden reasoning)."""
        if phase not in ('locate', 'patch'):
            raise ValueError('unknown phase')
        left = self.total - self.used
        if phase == 'patch':
            left = min(left, self.patch_limit - self.patch_used)
        if (self.stopped or self.calls >= self.max_calls or left <= 0
                or len(prompt.encode()) > self.max_bytes):
            self.stopped = True
            raise BudgetStop('preflight limit')
        self.calls += 1
        self.stopped = True
        raw, tokens = send(left)
        if type(tokens) is not int or tokens <= 0:
            raise BudgetStop('unmetered response')
        self.used += tokens
        if phase == 'patch':
            self.patch_used += tokens
        if tokens > left:
            raise BudgetStop('token limit exceeded')
        self.stopped = False
        return raw
