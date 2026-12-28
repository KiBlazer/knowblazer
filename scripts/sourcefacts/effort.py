"""Offline Go repair experiments. No automatic writes or model calls."""
import json
import re
import subprocess


class Policy:
    """Soft total-token thresholds for opening another search turn."""

    def __init__(self, lines):
        if type(lines) is not int or lines <= 0:
            raise ValueError("positive excerpt line count required")
        self.tier, self.searches, self.threshold = (
            ("short", 0, 1800) if lines <= 64 else
            ("medium", 1, 3500) if lines <= 128 else
            ("long", 2, 5500)
        )
        self.used = 0
        self.stopped = self.searches == 0

    def observe(self, status, tokens, useful):
        if type(tokens) is not int or tokens < 0:
            raise ValueError("invalid turn usage")
        self.used += tokens
        if not self.stopped:
            self.searches -= 1
            self.stopped = (self.searches == 0 or self.used >= self.threshold
                            or status not in ("hit", "empty") or useful)
        return self.stopped

    def search(self, budget, demand, term, lookup, tokens):
        """Handle one tool request; stop means the next reply must be final."""
        if self.stopped:
            return {"status": "closed", "result": "", "hint": "", "stop": True}
        result = budget.request(term, lookup)
        hint = demand.offer(result["status"], term)
        useful = located(term, result["result"], hint)
        stop = self.observe(result["status"], tokens, useful)
        self.stopped = stop or result["stop"]
        return {**result, "hint": hint, "stop": self.stopped}


def located(term, result, hint=""):
    """An exact declaration, quoted literal or scoped call can end lookup."""
    if hint:
        return True
    term = term.strip().removeprefix("func ").removesuffix("(")
    if not term:
        return False
    if any(mark + term + mark in result for mark in ('"', '`')):
        return True
    return bool(re.fullmatch(r"[A-Za-z_]\w*", term, re.ASCII)
                and re.search(r"\bfunc\s+(?:\([^)]*\)\s*)?" + re.escape(term)
                              + r"\s*\(", result))


def _unique(pairs):
    obj = {}
    for key, value in pairs:
        if key in obj:
            raise ValueError("duplicate key")
        obj[key] = value
    return obj


def parse(reply):
    """Accept one bare or fenced object. Never merge alternative responses."""
    raw = reply.strip()
    fence = re.fullmatch(r'```(?:json)?\s*(.*?)\s*```', raw, re.S | re.I)
    if fence:
        raw = fence[1]
    obj = json.loads(raw, object_pairs_hook=_unique)
    if not isinstance(obj, dict) or sum(k in obj for k in ("grep", "edits", "abstain")) != 1:
        raise ValueError("expected one action")
    return obj


def patch(source, reply, visible=None):
    """Validate all original coordinates before applying changes in memory."""
    edits = parse(reply).get("edits")
    if not isinstance(edits, list) or not edits:
        raise ValueError("no edits")
    lines = source.splitlines()
    changes = []
    for e in edits:
        if not isinstance(e, dict):
            raise ValueError("invalid edit")
        start, end, code = (e.get(key) for key in ("start", "end", "code"))
        if (type(start) is not int or type(end) is not int
                or not 1 <= start <= end <= len(lines) or not isinstance(code, str)):
            raise ValueError("invalid edit coordinates or text")
        if visible is not None and any(n not in visible for n in range(start, end+1)):
            raise ValueError("outside excerpt")
        changes.append((start, end, code))
    boundary = len(lines)+1
    for start, end, code in sorted(changes, reverse=True):
        if end >= boundary:
            raise ValueError("overlapping edits")
        boundary = start
        lines[start-1:end] = code.splitlines()
    candidate = "\n".join(lines)+"\n"
    if candidate.rstrip() == source.rstrip() or not re.match(r'\s*package\s+\w+',candidate):
        raise ValueError("empty change or missing package")
    fmt = subprocess.run(["gofmt"], input=candidate, text=True,
                         capture_output=True, timeout=5)
    if fmt.returncode:
        raise ValueError("invalid Go syntax")
    return fmt.stdout


def repair(source, reply, visible=None):
    """Return (formatted Go, repair tag); caller must still run its tests."""
    try:
        return patch(source, reply, visible), "formatted"
    except ValueError as exc:
        if str(exc) != "invalid Go syntax":
            raise
    # A complete function or loop replacement may already close the function while
    # the untouched line immediately after the edit also closes it. Remove
    # only a uniquely identified extra brace from the proposed text.
    obj = parse(reply)
    original = source.splitlines()
    touched = {e["start"] for e in obj["edits"]}
    candidates = []
    for e in obj["edits"]:
        end = e["end"]
        if end >= len(original) or end+1 in touched:
            continue
        if visible is not None and end+1 not in visible:
            continue
        lines = e["code"].splitlines()
        if not lines or lines[-1] != original[end] or lines[-1].strip() != "}":
            continue
        old = original[e["start"]-1]
        indent = lines[-1][:-1]
        function = not indent and old.startswith("func ") and lines[0].startswith("func ")
        loop = (bool(indent) and old == lines[0] and old.startswith(indent + "for ")
                and old.endswith("{"))
        if function or loop:
            candidates.append(e)
    if len(candidates) != 1:
        raise ValueError("no unique boundary repair")
    edit = candidates[0]
    edit["code"] = "\n".join(edit["code"].splitlines()[:-1])
    return patch(source, json.dumps(obj), visible), "duplicate-closing-brace"
