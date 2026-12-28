import json
import unittest

from effort import Policy, located, patch, repair


def response(start, end, code):
    return json.dumps({"edits": [{"start": start, "end": end, "code": code}]})


class EffortGuardTests(unittest.TestCase):
    def test_boundaries(self):
        expected = {1: 0, 64: 0, 65: 1, 128: 1, 129: 2}
        for lines, searches in expected.items():
            with self.subTest(lines=lines):
                self.assertEqual(Policy(lines).searches, searches)
        with self.assertRaises(ValueError):
            Policy(-1)

    def test_stop_conditions(self):
        self.assertTrue(Policy(129).observe("duplicate", 1, False))
        self.assertTrue(Policy(129).observe("empty", 5500, False))
        self.assertTrue(Policy(129).observe("hit", 10, True))
        p = Policy(129)
        self.assertFalse(p.observe("hit", 12, False))
        self.assertTrue(p.observe("empty", 15, False))
        self.assertTrue(p.observe("hit", 0, False))
        self.assertEqual(p.used, 27)

    def test_declaration_literal_and_weak_mentions(self):
        self.assertTrue(located("Load", "func (s *Store) Load()"))
        self.assertTrue(located("AGENTS.md", 'join(dir, "AGENTS.md")'))
        self.assertTrue(located("Load", "", "Static call only: x.Load"))
        self.assertFalse(located("Load", "func LoadTable()"))
        self.assertFalse(located("Load", " // maybe Load after saving"))
        self.assertFalse(located("Load", "loader.Load()"))

    def test_only_visible_changes(self):
        src = "package demo\nvar a = 1\nvar b = 2\n"
        with self.assertRaises(ValueError):
            patch(src, response(2, 3, "var a = 4"), {1, 2})
        with self.assertRaises(ValueError):
            patch(src, '{"edits":[],"edits":[]}')
        with self.assertRaises(ValueError):
            patch(src, '{"grep":"x","edits":[]}')
        with self.assertRaises(ValueError):
            patch(src, response(2, 2, "var a = 1"))

    def test_one_boundary_duplicate_only(self):
        src = "package demo\nfunc a() int {\n return 1\n}\n"
        raw = response(2, 3, "func a() int {\n return 2\n}")
        fixed, tag = repair(src, raw, {2, 3, 4})
        self.assertIn("return 2", fixed)
        self.assertEqual(tag, "duplicate-closing-brace")
        with self.assertRaises(ValueError):
            repair(src, raw, {2, 3})
        with self.assertRaises(ValueError):
            repair(src, response(3, 3, "return 2\n}"))

    def test_multiple_repairs_rejected(self):
        src = "package demo\nfunc a() {\n}\nfunc b() {\n}\n"
        edits = [json.loads(response(i, i, "func x() {\n}"))["edits"][0]
                 for i in (2, 4)]
        with self.assertRaises(ValueError):
            repair(src, json.dumps({"edits": edits}))

    def test_effective_lookup_prevents_followup(self):
        from search_budget import SearchBudget
        from demand import Demand
        p = Policy(200)
        gate = Demand(lambda: self.fail("unnecessary extraction"))
        budget = SearchBudget()
        r = p.search(budget, gate, "Load", lambda _: "func Load() {}", 100)
        self.assertTrue(r["stop"])
        r = p.search(budget, gate, "Other", lambda _: self.fail("extra lookup"), 200)
        self.assertEqual(r["status"], "closed")
        self.assertEqual(budget.calls, 1)

    def test_no_search_when_short(self):
        self.assertEqual(Policy(50).search(None, None, "term", None, 10)["status"], "closed")

    def test_loop_boundary_requires_identical_header(self):
        src = "package demo\nfunc f() {\n\tfor i := range xs {\n\t\tuse(i)\n\t}\n}\n"
        code = "\tfor i := range xs {\n\t\tkeep(i)\n\t}"
        result, tag = repair(src, response(3, 4, code), {3, 4, 5})
        self.assertEqual(tag, "duplicate-closing-brace")
        self.assertIn("keep(i)", result)
        for unsafe in (code.replace("xs", "ys"), code[:-2]+"}"):
            with self.assertRaises(ValueError):
                repair(src, response(3, 4, unsafe))
