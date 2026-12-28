import json
import unittest

from effort import Policy, patch


def go_source():
    return (
        "package main\n"
        "\n"
        "var (\n"
        "\ta = 1\n"
        "\tb = 2\n"
        ")\n"
        "\n"
        "func main() {\n"
        "\tprintln(a + b)\n"
        "}\n"
    )


def reply_with(*edits):
    return json.dumps({"edits": list(edits)})


class PatchTests(unittest.TestCase):
    def assertGoEqual(self, actual, expected):
        self.assertEqual(actual.rstrip("\n"), expected.rstrip("\n"))

    def test_accepts_fenced_single_json(self):
        reply = (
            " \n```json\n"
            + reply_with({"start": 4, "end": 4, "code": "\ta = 3"})
            + "\n```\n"
        )
        expected = go_source().replace("\ta = 1\n", "\ta = 3\n")
        self.assertGoEqual(patch(go_source(), reply), expected)

    def test_applies_inclusive_line_range(self):
        reply = reply_with(
            {"start": 4, "end": 5, "code": "\ta = 3\n\tb = 4"}
        )
        expected = go_source().replace(
            "\ta = 1\n\tb = 2\n", "\ta = 3\n\tb = 4\n"
        )
        self.assertGoEqual(patch(go_source(), reply), expected)

    def test_applies_multiple_edits_using_original_line_numbers(self):
        reply = reply_with(
            {"start": 4, "end": 4, "code": "\ta = 3\n\tc = 4"},
            {"start": 9, "end": 9, "code": "\tprintln(a + b + 1)"},
        )
        expected = (
            "package main\n"
            "\n"
            "var (\n"
            "\ta = 3\n"
            "\tc = 4\n"
            "\tb = 2\n"
            ")\n"
            "\n"
            "func main() {\n"
            "\tprintln(a + b + 1)\n"
            "}\n"
        )
        self.assertGoEqual(patch(go_source(), reply), expected)

    def test_allows_adjacent_non_overlapping_edits(self):
        reply = reply_with(
            {"start": 4, "end": 4, "code": "\ta = 3"},
            {"start": 5, "end": 5, "code": "\tb = 4"},
        )
        expected = go_source().replace(
            "\ta = 1\n\tb = 2\n", "\ta = 3\n\tb = 4\n"
        )
        self.assertGoEqual(patch(go_source(), reply), expected)

    def test_rejects_invalid_ranges(self):
        cases = {
            "zero start": {"start": 0, "end": 1, "code": "package main"},
            "negative start": {"start": -1, "end": 2, "code": "package main"},
            "zero end": {"start": 1, "end": 0, "code": "package main"},
            "start after end": {"start": 5, "end": 4, "code": "\tb = 2"},
            "end past source": {"start": 4, "end": 11, "code": "\ta = 3"},
        }
        for name, edit in cases.items():
            with self.subTest(name=name):
                with self.assertRaises(ValueError):
                    patch(go_source(), reply_with(edit))

    def test_rejects_bool_indices(self):
        source = "package main\n\nfunc main() {\n\tprintln(\"hi\")\n}\n"
        cases = {
            "bool start": {
                "start": True,
                "end": 2,
                "code": "package main",
            },
            "bool end": {
                "start": 1,
                "end": True,
                "code": "package main",
            },
            "both bool": {
                "start": True,
                "end": True,
                "code": "package main",
            },
        }
        for name, edit in cases.items():
            with self.subTest(name=name):
                with self.assertRaises(ValueError):
                    patch(source, reply_with(edit))

    def test_rejects_overlapping_edits(self):
        cases = {
            "same line": [
                {"start": 4, "end": 4, "code": "\ta = 3"},
                {"start": 4, "end": 4, "code": "\ta = 4"},
            ],
            "shared boundary": [
                {"start": 4, "end": 5, "code": "\ta = 3\n\tb = 4"},
                {"start": 5, "end": 5, "code": "\tb = 9"},
            ],
        }
        for name, edits in cases.items():
            with self.subTest(name=name):
                with self.assertRaises(ValueError):
                    patch(go_source(), reply_with(*edits))

    def test_rejects_invalid_go_syntax(self):
        reply = reply_with({"start": 4, "end": 4, "code": "\ta ="})
        with self.assertRaises(ValueError):
            patch(go_source(), reply)

    def test_rejects_empty_responses(self):
        cases = [
            "",
            "   \n\t",
            "{}",
            reply_with(),
            "```json\n```",
        ]
        for reply in cases:
            with self.subTest(reply=reply):
                with self.assertRaises(ValueError):
                    patch(go_source(), reply)

    def test_rejects_ambiguous_responses(self):
        one = reply_with({"start": 4, "end": 4, "code": "\ta = 3"})
        two = reply_with({"start": 5, "end": 5, "code": "\tb = 4"})
        cases = {
            "two fenced blocks": (
                "```json\n" + one + "\n```\n```json\n" + two + "\n```"
            ),
            "two bare objects": one + "\n" + two,
            "two objects in prose": "first " + one + " second " + two,
        }
        for name, reply in cases.items():
            with self.subTest(name=name):
                with self.assertRaises(ValueError):
                    patch(go_source(), reply)


class PolicyTests(unittest.TestCase):
    def test_continues_with_positive_tokens_and_no_useful_hit(self):
        policy = Policy(150)
        self.assertFalse(policy.observe("hit", 1, False))

    def test_stops_on_useful_hit(self):
        policy = Policy(150)
        self.assertTrue(policy.observe("hit", 1, True))

    def test_stops_on_token_exhaustion(self):
        policy = Policy(150)
        self.assertTrue(policy.observe("empty", 5500, False))

    def test_no_further_search_after_useful_stop(self):
        policy = Policy(150)
        self.assertTrue(policy.observe("hit", 1, True))
        self.assertTrue(policy.observe("hit", 1, False))

    def test_no_further_search_after_token_exhaustion_stop(self):
        policy = Policy(150)
        self.assertTrue(policy.observe("empty", 5500, False))
        self.assertTrue(policy.observe("hit", 1, False))


if __name__ == "__main__":
    unittest.main()
