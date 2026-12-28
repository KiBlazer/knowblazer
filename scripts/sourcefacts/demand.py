"""Per-task, lazy, bounded static evidence for a search feedback message."""
import json
import re
import subprocess


def source_loader(binary, repo, commit, query, entry, target, *, via="", method="", saved=None):
    """Bind extraction to one immutable snapshot. Optional cache must revalidate."""
    cmd = [binary, "-repo", repo, "-commit", commit, "-query", query,
           "-from", entry, "-to", target, "-via", via, "-method", method]
    if saved is not None:
        cmd.extend(["-verify", saved])

    def load():
        data = subprocess.check_output(cmd, timeout=3, stderr=subprocess.PIPE)
        packet = json.loads(data)
        if packet.get("Commit") != commit or not packet.get("Scope"):
            raise ValueError("unbound source packet")
        return packet

    return load


class Demand:
    """Call once per search result, with a fresh instance for each task."""

    def __init__(self, load, limit=180):
        if type(limit) is not int or limit < 0:
            raise ValueError("invalid byte limit")
        self.load = load
        self.limit = limit
        self.attempted = False
        self.injected = False
        self.reason = "idle"

    def offer(self, status, term):
        if self.attempted or not self.limit or status not in ("empty", "request"):
            return ""
        if not isinstance(term, str):
            return ""
        name = term.strip().removeprefix("func ").removesuffix("(")
        if not re.fullmatch(r"[A-Za-z_]\w*(?:\.[A-Za-z_]\w*){0,2}", name, re.ASCII):
            return ""
        self.attempted = True
        try:
            edges = self.load().get("Chain", [])
            if not isinstance(edges, list):
                raise ValueError("invalid chain")
            names = {e[k] for e in edges for k in ("Caller", "Callee")}
            matches = {n for n in names if n == name or n.endswith("." + name)}
            if len(matches) != 1:
                self.reason = "missing-or-ambiguous"
                return ""
            symbol = matches.pop()
            # Prefer the call site entering the symbol. Never splice edges.
            chosen = next((e for e in edges if e["Callee"] == symbol), None)
            if chosen is None:
                chosen = next(e for e in edges if e["Caller"] == symbol)
            line = chosen["Line"]
            if type(line) is not int or line <= 0:
                raise ValueError("invalid line")
            text = "Static call only: {Caller} -> {Callee} {File}:{Line}".format(**chosen)
            if len(text.encode()) > self.limit or not text.isprintable():
                self.reason = "over-budget-or-invalid"
                return ""
        except (OSError, subprocess.SubprocessError, ValueError, KeyError, TypeError, AttributeError):
            self.reason = "unavailable"
            return ""
        self.reason = "injected"
        self.injected = True
        return text


def search_feedback(budget, demand, term, lookup):
    """Attach a hint to existing search feedback without initiating a model turn."""
    decision = budget.request(term, lookup)
    hint = demand.offer(decision["status"], term)
    return {**decision, "hint": hint}
