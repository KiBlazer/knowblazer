"""Tests for demand.Demand."""

import copy
import unittest

from demand import Demand


def make_chain(file="internal/mcp/mcp.go", line=42):
    return {
        "Chain": [
            {
                "Caller": "mcp.Serve",
                "Callee": "capture.Save",
                "File": file,
                "Line": line,
            }
        ]
    }


class Loader:
    """Counting loader returning a freshly copied chain dict on every call."""

    def __init__(self, data=None, exc=None):
        self.calls = 0
        self.data = make_chain() if data is None else data
        self.exc = exc

    def __call__(self):
        self.calls += 1
        if self.exc is not None:
            raise self.exc
        return copy.deepcopy(self.data)


class DemandTest(unittest.TestCase):

    def assertHint(self, text, limit=180):
        self.assertIsInstance(text, str)
        self.assertTrue(text, "expected a hint line, got empty string")
        self.assertIn("capture.Save", text)
        self.assertIn(":42", text)
        self.assertLessEqual(len(text.encode("utf-8")), limit)
        self.assertEqual(len(text.strip().splitlines()), 1)
        self.assertNotIn("\r", text)

    # --- lazy loading -------------------------------------------------

    def test_construction_does_not_load(self):
        loader = Loader()
        d = Demand(loader, limit=180)
        self.assertEqual(loader.calls, 0)
        self.assertEqual(d.offer("duplicate", "Other"), "")
        self.assertEqual(loader.calls, 0)

    def test_construction_with_default_limit_does_not_load(self):
        loader = Loader()
        d = Demand(loader)
        self.assertEqual(loader.calls, 0)
        # A first real match triggers the load lazily.
        self.assertHint(d.offer("empty", "Save"), limit=180)
        self.assertGreaterEqual(loader.calls, 1)

    def test_empty_terms_do_not_load(self):
        loader = Loader()
        d = Demand(loader, limit=180)
        for status in ("empty", "request", "hit"):
            self.assertEqual(d.offer(status, ""), "", status)
        self.assertEqual(loader.calls, 0)

    def test_matching_symbol_loads(self):
        loader = Loader()
        d = Demand(loader, limit=180)
        self.assertHint(d.offer("empty", "Save"))
        self.assertGreaterEqual(loader.calls, 1)

    # --- matching rules -----------------------------------------------

    def test_empty_status_for_symbol_save_returns_hint(self):
        loader = Loader()
        d = Demand(loader, limit=180)
        self.assertHint(d.offer("empty", "Save"))

    def test_request_status_for_full_callee_returns_hint(self):
        loader = Loader()
        d = Demand(loader, limit=180)
        self.assertHint(d.offer("request", "capture.Save"))

    def test_hit_status_is_ignored(self):
        loader = Loader()
        d = Demand(loader, limit=180)
        self.assertEqual(d.offer("hit", "Save"), "")
        self.assertEqual(d.offer("hit", "capture.Save"), "")
        # An ignored hit does not consume the one-time hint.
        self.assertHint(d.offer("empty", "Save"))

    def test_unrelated_symbols_return_empty(self):
        loader = Loader()
        d = Demand(loader, limit=180)
        unrelated = (
            "Other",
            "Delete",
            "SaveFile",
            "capture.Delete",
            "capture.Load",
            "::",
            ".",
        )
        for status in ("empty", "request"):
            for term in unrelated:
                self.assertEqual(d.offer(status, term), "", (status, term))

    # --- injection safety ---------------------------------------------

    def test_injection_terms_on_unrelated_symbols_are_ignored(self):
        loader = Loader()
        d = Demand(loader, limit=180)
        injections = (
            "Save; rm -rf /",
            "Save && id",
            "Save || id",
            "Save | cat /etc/passwd",
            "Save$(id)",
            "Save`id`",
            "capture.Save; echo pwned",
            "capture.Save && id",
            "capture.Save`id`",
            "' OR 1=1 --",
        )
        for status in ("empty", "request"):
            for term in injections:
                out = d.offer(status, term)
                self.assertEqual(out, "", (status, term))
                self.assertNotIn("pwned", out)
                self.assertNotIn("capture.Save", out)
        # Rejected terms never break a later legitimate offer.
        self.assertHint(d.offer("empty", "Save"))

    # --- duplicates ----------------------------------------------------

    def test_duplicate_symbol_offers_emit_hint_at_most_once(self):
        loader = Loader()
        d = Demand(loader, limit=180)
        results = [d.offer("empty", "Save") for _ in range(4)]
        self.assertHint(results[0])
        self.assertEqual(results[1:], ["", "", ""])
        self.assertEqual(sum(1 for r in results if r), 1)

    def test_duplicate_request_offers_emit_hint_at_most_once(self):
        loader = Loader()
        d = Demand(loader, limit=180)
        results = [d.offer("request", "capture.Save") for _ in range(3)]
        self.assertHint(results[0])
        self.assertEqual(results[1:], ["", ""])
        self.assertEqual(sum(1 for r in results if r), 1)

    # --- degenerate chain / failures ----------------------------------

    def test_empty_chain_returns_empty(self):
        loader = Loader(data={"Chain": []})
        d = Demand(loader, limit=180)
        self.assertEqual(d.offer("empty", "Save"), "")
        self.assertEqual(d.offer("request", "capture.Save"), "")

    def test_timeout_is_ignored(self):
        loader = Loader(exc=TimeoutError("slow"))
        d = Demand(loader, limit=180)
        self.assertEqual(d.offer("empty", "Save"), "")
        self.assertEqual(d.offer("request", "capture.Save"), "")

    def test_budget_too_small_returns_empty(self):
        for limit in (0, 5, 10, 14):
            loader = Loader()
            d = Demand(loader, limit=limit)
            self.assertEqual(d.offer("empty", "Save"), "", limit)
            self.assertEqual(d.offer("request", "capture.Save"), "", limit)

    # --- byte length budget -------------------------------------------

    def test_default_budget_is_180_bytes(self):
        loader = Loader()
        d = Demand(loader, limit=180)
        self.assertHint(d.offer("empty", "Save"), limit=180)

    def test_explicit_budget_respected(self):
        loader = Loader()
        d = Demand(loader, limit=72)
        self.assertHint(d.offer("request", "capture.Save"), limit=72)

    def test_oversize_location_is_not_truncated(self):
        for path in ("segment/" * 60, "é" * 70):
            d = Demand(Loader(make_chain(file=path)))
            self.assertEqual(d.offer("request", "capture.Save"), "")
            self.assertEqual(d.reason, "over-budget-or-invalid")

    def test_utf8_exact_budget(self):
        data = make_chain(file="例.go")
        hint = Demand(Loader(data)).offer("empty", "Save")
        n = len(hint.encode())
        self.assertHint(Demand(Loader(data), n).offer("empty", "Save"), n)
        self.assertFalse(Demand(Loader(data), n-1).offer("empty", "Save"))

    def test_ambiguous_and_no_second_extraction(self):
        data = make_chain()
        data["Chain"].append(dict(data["Chain"][0], Callee="other.Save"))
        loader = Loader(data)
        d = Demand(loader)
        self.assertEqual(d.offer("empty", "Save"), "")
        self.assertEqual(d.offer("request", "capture.Save"), "")
        self.assertEqual(loader.calls, 1)

    def test_qualified_disambiguation(self):
        data = make_chain()
        data["Chain"].append(dict(data["Chain"][0], Callee="other.Save"))
        self.assertHint(Demand(Loader(data)).offer("request", "capture.Save"))

    def test_blank_status_is_not_an_empty_search(self):
        loader = Loader()
        self.assertFalse(Demand(loader).offer("", "Save"))
        self.assertEqual(loader.calls, 0)

    def test_search_feedback(self):
        from search_budget import SearchBudget
        from demand import search_feedback
        budget, loader = SearchBudget(), Loader()
        gate = Demand(loader)
        first = search_feedback(budget, gate, "Other", lambda _: "definition")
        self.assertEqual(first["result"], "definition")
        self.assertFalse(first["hint"])
        self.assertEqual(loader.calls, 0)
        last = search_feedback(budget, gate, "Save", lambda _: " ")
        self.assertEqual(last["status"], "empty")
        self.assertTrue(last["stop"])
        self.assertHint(last["hint"])
        self.assertEqual(budget.calls, 2)
        self.assertEqual(loader.calls, 1)
