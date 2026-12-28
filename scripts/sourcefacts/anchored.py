"""Exact Go replacements and isolated, all-or-nothing snapshot publication."""
import hashlib
import os
from pathlib import Path
import shutil
import subprocess
import tempfile


def digest(data):
    return hashlib.sha256(data).hexdigest()


def render(source, changes, scopes):
    """Resolve every anchor against the original. Scope offsets are characters."""
    spans = []
    for change in changes:
        old, new = change["old"], change["new"]
        if not isinstance(old, str) or not isinstance(new, str) or not old.strip() or old == new:
            raise ValueError("invalid replacement")
        start = source.find(old)
        if start < 0 or source.find(old, start + 1) >= 0:
            raise ValueError("missing or ambiguous anchor")
        end = start + len(old)
        if not any(lo <= start and end <= hi for lo, hi in scopes):
            raise ValueError("outside selected function")
        spans.append((start, end, new))
    boundary = len(source)
    candidate = source
    for start, end, new in sorted(spans, reverse=True):
        if end > boundary:
            raise ValueError("overlapping anchors")
        candidate = candidate[:start] + new + candidate[end:]
        boundary = start
    if candidate == source:
        raise ValueError("empty patch")
    result = subprocess.run(["gofmt"], input=candidate, text=True, capture_output=True, timeout=5)
    if result.returncode:
        raise ValueError("invalid Go syntax")
    if result.stdout == source:
        raise ValueError("no change after formatting")
    return result.stdout


def publish(snapshot, parent, selected, edits, validate):
    """Publish a new ready directory under a private parent, never edit a checkout.

    snapshot maps relative names to immutable bytes. selected maps editable
    names to (source SHA-256, allowed character intervals). validate must be
    a trusted callback running compilation and tests in a read-only sandbox.
    """
    for name, data in snapshot.items():
        path = Path(name)
        if (not name or path.is_absolute() or str(path) != name or name == "."
                or any(s.lower() in {"..", ".git", "quarantine"} for s in path.parts)
                or not isinstance(data, bytes)):
            raise ValueError("invalid snapshot entry")
    if not selected or not isinstance(edits, list):
        raise ValueError("missing selection or edits")
    grouped = {name: [] for name in selected}
    for edit in edits:
        if not isinstance(edit, dict) or set(edit) != {"file", "old", "new"}:
            raise ValueError("unexpected edit fields")
        if edit["file"] not in grouped:
            raise ValueError("unselected file")
        grouped[edit["file"]].append(edit)
    updated = dict(snapshot)
    for name, (sha, scopes) in selected.items():
        if (name not in snapshot or not name.endswith(".go") or name.endswith("_test.go")
                or digest(snapshot[name]) != sha):
            raise ValueError("invalid or stale source")
        updated[name] = render(snapshot[name].decode(), grouped[name], scopes).encode()

    job = Path(tempfile.mkdtemp(dir=parent, prefix="candidate-"))
    staging = job / "staging"
    try:
        for name, data in updated.items():
            target = staging / name
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(data)
        if validate(staging) is not True:
            raise ValueError("acceptance failed")
        if staging.is_symlink():
            raise ValueError("replaced staging directory")
        seen = set()
        for folder, dirs, files in os.walk(staging):
            for item in dirs + files:
                path = Path(folder) / item
                if path.is_symlink():
                    raise ValueError("unexpected symlink")
                if item in files:
                    key = path.relative_to(staging).as_posix()
                    if not path.is_file() or key not in updated or path.read_bytes() != updated[key]:
                        raise ValueError("snapshot changed during validation")
                    seen.add(key)
        if seen != set(updated):
            raise ValueError("incomplete snapshot")
        return staging.rename(job / "ready")
    except BaseException:
        shutil.rmtree(job, ignore_errors=True)
        raise
