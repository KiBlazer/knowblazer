"""Offline Go proposals. Relevance never grants write access."""
from dataclasses import dataclass

from anchored import digest
from navigation import ScopeViolation, align, patch, reply, selection


def relevant(raw, visible, groups=0):
    obj = reply(raw)
    if set(obj) == {'expand'}:
        return selection(raw, visible, groups)
    ids = obj.get('relevant')
    if (set(obj) != {'relevant'} or not isinstance(ids, list) or not 1 <= len(ids) <= 5
            or any(type(i) is not int or i not in visible for i in ids)
            or len(set(ids)) != len(ids)):
        raise ValueError('invalid relevant IDs')
    return obj


@dataclass(frozen=True)
class Function:
    path: str
    sha: str
    start: int
    end: int


@dataclass(frozen=True)
class Request:
    functions: frozenset
    changes: tuple


def resolve(raw, snapshot, shown, *, granted, reviewable, required=(), approve=None):
    """Resolve a single proposal. All scopes and policy come from the trusted driver.

    shown includes read-only context. Only explicitly reviewable functions can
    be submitted for a single independent decision on the unchanged proposal.
    The returned subset must still go through anchored.publish.
    """
    shown = frozenset(shown)
    granted, reviewable = frozenset(granted), frozenset(reviewable)
    if granted & reviewable:
        raise ScopeViolation('conflicting policy')
    by_path = {}
    for fn in shown:
        path = fn.path
        if (path not in snapshot or not path.endswith('.go') or path.endswith('_test.go')
                or digest(snapshot[path]) != fn.sha
                or not 0 <= fn.start < fn.end <= len(snapshot[path].decode())):
            raise ScopeViolation('invalid or stale scope')
        peers = by_path.setdefault(path, [])
        if any(fn.start < other.end and other.start < fn.end for other in peers):
            raise ScopeViolation('overlapping scopes')
        peers.append(fn)
    edits = patch(raw, by_path, required=())
    used, spans = set(), []
    for edit in edits:
        path = edit['file']
        source = snapshot[path].decode()
        peers = by_path[path]
        old = align(source, edit['old'], [(f.start, f.end) for f in peers])
        start = source.index(old)
        end = start + len(old)
        if source.find(old, start + 1) >= 0 or old == edit['new']:
            raise ScopeViolation('ambiguous or empty edit')
        owner = next((f for f in peers if f.start <= start and end <= f.end), None)
        if owner is None or (owner not in granted and owner not in reviewable):
            raise ScopeViolation('outside permitted functions')
        if any(p == path and lo < end and start < hi for p, lo, hi in spans):
            raise ScopeViolation('overlapping edits')
        spans.append((path, start, end))
        edit['old'] = old
        used.add(owner)
    if not set(required) <= used:
        raise ScopeViolation('missing mandatory function')
    pending = frozenset(used - granted)
    if pending:
        changes = tuple((e['file'], e['old'], e['new']) for e in edits)
        if approve is None or approve(Request(pending, changes)) is not True:
            raise ScopeViolation('scope request denied')
    scopes = {}
    for f in sorted(used, key=lambda item: (item.path, item.start)):
        scopes.setdefault(f.path, (f.sha, []))[1].append((f.start, f.end))
    return scopes, edits
