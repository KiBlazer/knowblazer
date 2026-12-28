"""Offline checks, no network or model use."""
from pathlib import Path
import runpy
import tempfile
import unittest

here = Path(__file__).parent
score = runpy.run_path(str(here / "score-facts.py"))["score"]
replay = runpy.run_path(str(here / "replay-facts.py"))["replay"]


class FactChecks(unittest.TestCase):
    def setUp(self):
        self.packet = {"query": "port?", "project": "app",
                       "sources": [{"id": "a", "text": "port 8080"},
                                   {"id": "b", "text": "old port 8000"}]}
        self.case = dict(query="port?", project="app",
                         accept=[{"ref": "new"}], forbid=["old"])
        self.refs = {"a": "new", "b": "old"}
        self.values = ["8080"]

    def classify(self, raw):
        return score(self.case, self.packet, self.refs, self.values, raw)[0]

    def test_provenance_and_value(self):
        for raw, expected in [
            ('{"source":"a","value":"8080"}', "correct"),
            ('{"source":"b","value":"8000"}', "forbidden"),
            ('{"source":"a","value":"8000"}', "ungrounded"),
            ('{"source":"missing","value":"8080"}', "ungrounded"),
            ('{"source":"a","value":"port 8080"}', "value_mismatch"),
            ('{"source":"a","value":"","value":"8080"}', "invalid"),
            ('{"source":"a","value":""}', "invalid"),
            ('{"source":"","value":""}', "miss"),
        ]:
            self.assertEqual(self.classify(raw), expected)

    def test_retrieval_vs_abstention(self):
        empty = '{"source":"","value":""}'
        self.packet["sources"].pop(0)
        self.assertEqual(self.classify(empty), "retrieval_miss")
        self.case.update(accept=[], forbid=[])
        self.values = []
        self.assertEqual(self.classify(empty), "rejected")
        self.assertEqual(self.classify('{"source":"b","value":"8000"}'), "false_accept")

    def test_unknown_packet_rejected(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp)
            (path / "factholdout.packets").write_text("[]")
            with self.assertRaisesRegex(SystemExit, "unrecognized"):
                replay(path, "factholdout")


if __name__ == "__main__":
    unittest.main()
