"""A tiny, dependency-free helper for bounded literal searches."""


class SearchBudget:
    """Bound lookup calls, reject invalid terms, and reject duplicates.

    ``request(term, lookup)`` returns a dict with:
      - ``status``: hit, empty, duplicate, exhausted, or invalid
      - ``result``: stripped lookup text on a hit, otherwise an empty string
      - ``stop``: True once the caller should stop searching

    Once stopped (after a duplicate or once the call budget is used), no
    further lookup call is made.
    """

    def __init__(self, limit=2):
        if isinstance(limit, bool) or not isinstance(limit, int):
            raise TypeError("limit must be an integer")
        if limit < 0:
            raise ValueError("limit must be non-negative")
        self.limit = limit
        self.calls = 0
        self._seen = set()
        self._stopped = False

    def request(self, term, lookup):
        """Search for ``term`` using ``lookup`` without exceeding the budget."""
        if not isinstance(term, str):
            return {"status": "invalid", "result": "", "stop": self._stopped}

        normalized = term.strip()
        if not normalized:
            return {"status": "invalid", "result": "", "stop": self._stopped}

        key = normalized.casefold()
        if key in self._seen:
            self._stopped = True
            return {"status": "duplicate", "result": "", "stop": True}

        if self._stopped or self.calls >= self.limit:
            self._stopped = True
            return {"status": "exhausted", "result": "", "stop": True}

        if not callable(lookup):
            raise TypeError("lookup must be callable")

        self.calls += 1
        try:
            raw = lookup(normalized)
        finally:
            if self.calls >= self.limit:
                self._stopped = True

        # The literal search was actually performed; remember it even if it
        # yielded no evidence.
        self._seen.add(key)

        if raw is None:
            text = ""
        elif isinstance(raw, str):
            text = raw.strip()
        else:
            text = str(raw).strip()

        if not text:
            return {"status": "empty", "result": "", "stop": self._stopped}

        return {"status": "hit", "result": text, "stop": self._stopped}
