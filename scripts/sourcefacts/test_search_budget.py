import unittest

from search_budget import SearchBudget


class SearchBudgetTests(unittest.TestCase):
    def test_default_limit_and_initial_calls(self):
        budget = SearchBudget()
        self.assertEqual(budget.limit, 2)
        self.assertEqual(budget.calls, 0)

    def test_trimmed_term_is_passed_to_lookup_and_result_is_stripped(self):
        seen = []

        def lookup(term):
            seen.append(term)
            return "  evidence text  "

        budget = SearchBudget(limit=2)
        response = budget.request("  Alpha  ", lookup)

        self.assertEqual(
            response,
            {"status": "hit", "result": "evidence text", "stop": False},
        )
        self.assertEqual(seen, ["Alpha"])
        self.assertEqual(budget.calls, 1)

    def test_duplicate_is_case_insensitive_stops_and_skips_lookup(self):
        seen = []

        def lookup(term):
            seen.append(term)
            return "first result"

        budget = SearchBudget(limit=5)
        first = budget.request("Alpha", lookup)
        second = budget.request("  alpha  ", lookup)

        self.assertEqual(
            first,
            {"status": "hit", "result": "first result", "stop": False},
        )
        self.assertEqual(
            second,
            {"status": "duplicate", "result": "", "stop": True},
        )
        self.assertEqual(seen, ["Alpha"])
        self.assertEqual(budget.calls, 1)

    def test_no_lookup_after_duplicate_stop(self):
        seen = []

        def lookup(term):
            seen.append(term)
            return "value"

        budget = SearchBudget(limit=5)
        budget.request("one", lookup)
        duplicate = budget.request("ONE", lookup)
        after_stop = budget.request("two", lookup)

        self.assertEqual(duplicate["status"], "duplicate")
        self.assertTrue(duplicate["stop"])
        self.assertEqual(
            after_stop,
            {"status": "exhausted", "result": "", "stop": True},
        )
        self.assertEqual(seen, ["one"])
        self.assertEqual(budget.calls, 1)

    def test_invalid_empty_and_whitespace_terms_do_not_call_lookup(self):
        seen = []

        def lookup(term):
            seen.append(term)
            return "should not be used"

        budget = SearchBudget(limit=2)

        for term in ("", "   ", "\t\n", None):
            response = budget.request(term, lookup)
            self.assertEqual(
                response,
                {"status": "invalid", "result": "", "stop": False},
            )

        self.assertEqual(seen, [])
        self.assertEqual(budget.calls, 0)

    def test_whitespace_only_lookup_result_is_empty_not_hit(self):
        seen = []

        def lookup(term):
            seen.append(term)
            return " \t\n "

        budget = SearchBudget(limit=2)
        response = budget.request("  term  ", lookup)

        self.assertEqual(
            response,
            {"status": "empty", "result": "", "stop": False},
        )
        self.assertEqual(seen, ["term"])
        self.assertEqual(budget.calls, 1)

        duplicate = budget.request("TERM", lookup)
        self.assertEqual(duplicate["status"], "duplicate")
        self.assertTrue(duplicate["stop"])
        self.assertEqual(seen, ["term"])
        self.assertEqual(budget.calls, 1)

    def test_empty_lookup_result_consumes_budget(self):
        budget = SearchBudget(limit=1)
        response = budget.request("term", lambda term: "   ")

        self.assertEqual(
            response,
            {"status": "empty", "result": "", "stop": True},
        )
        self.assertEqual(budget.calls, 1)

        exhausted = budget.request("other", lambda term: "never")
        self.assertEqual(exhausted["status"], "exhausted")
        self.assertTrue(exhausted["stop"])
        self.assertEqual(budget.calls, 1)

    def test_limit_bounds_lookup_calls_and_reports_stop(self):
        seen = []

        def lookup(term):
            seen.append(term)
            return "found " + term

        budget = SearchBudget(limit=2)
        first = budget.request("one", lookup)
        second = budget.request("two", lookup)
        third = budget.request("three", lookup)

        self.assertEqual(
            first,
            {"status": "hit", "result": "found one", "stop": False},
        )
        self.assertEqual(
            second,
            {"status": "hit", "result": "found two", "stop": True},
        )
        self.assertEqual(
            third,
            {"status": "exhausted", "result": "", "stop": True},
        )
        self.assertEqual(seen, ["one", "two"])
        self.assertEqual(budget.calls, 2)

    def test_zero_limit_exhausts_before_any_lookup(self):
        seen = []
        budget = SearchBudget(limit=0)
        response = budget.request("term", lambda term: seen.append(term) or "hit")

        self.assertEqual(
            response,
            {"status": "exhausted", "result": "", "stop": True},
        )
        self.assertEqual(seen, [])
        self.assertEqual(budget.calls, 0)

    def test_none_lookup_result_is_empty(self):
        budget = SearchBudget(limit=2)
        response = budget.request("term", lambda term: None)

        self.assertEqual(
            response,
            {"status": "empty", "result": "", "stop": False},
        )
        self.assertEqual(budget.calls, 1)

    def test_duplicate_detection_is_literal_not_regex(self):
        budget = SearchBudget(limit=3)
        first = budget.request("a.b", lambda term: "dot")
        second = budget.request("axb", lambda term: "x")

        self.assertEqual(first["status"], "hit")
        self.assertEqual(second["status"], "hit")
        self.assertEqual(budget.calls, 2)


if __name__ == "__main__":
    unittest.main()
