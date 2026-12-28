import tempfile
import unittest
from pathlib import Path

from anchored import digest, publish, render


class AnchoredTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.files = {"a.go": b"package x\nvar a = 1\n", "b.go": b"package x\nvar b = 2\n"}
        self.targets = {k: (digest(v), [(10, len(v))]) for k, v in self.files.items()}
        self.edits = [dict(file="a.go", old="a = 1", new="a = 3"),
                      dict(file="b.go", old="b = 2", new="b = 4")]

    def apply(self, check):
        return publish(self.files, self.root, self.targets, self.edits, check)

    def test_pair_appears_together(self):
        def check(stage):
            self.assertFalse((stage.parent / "ready").exists())
            return all((stage / e["file"]).read_text().find(e["new"]) >= 0 for e in self.edits)
        ready = self.apply(check)
        self.assertEqual(ready.name, "ready")
        self.assertEqual(len(list(ready.iterdir())), 2)
        self.assertIn(b"a = 1", self.files["a.go"])

    def test_second_file_invalid(self):
        self.edits[1]["new"] = "b = "
        with self.assertRaises(ValueError):
            self.apply(lambda _: self.fail("unexpected validation"))
        self.assertFalse(list(self.root.iterdir()))

    def test_incomplete_batch(self):
        self.edits.pop()
        with self.assertRaises(ValueError):
            self.apply(lambda _: True)

    def test_validation_failure_and_interruption(self):
        def interrupt(_):
            raise KeyboardInterrupt
        for callback, err in [(lambda _: False, ValueError), (interrupt, KeyboardInterrupt)]:
            with self.assertRaises(err):
                self.apply(callback)
            self.assertFalse(list(self.root.iterdir()))

    def test_validation_cannot_change_bytes(self):
        def change(stage):
            (stage / "a.go").write_text("changed")
            return True
        with self.assertRaises(ValueError):
            self.apply(change)
        self.assertFalse(list(self.root.iterdir()))

    def test_sha_and_scope(self):
        self.files["b.go"] += b"\n"
        with self.assertRaisesRegex(ValueError, "stale"):
            self.apply(lambda _: True)
        self.targets["b.go"] = (digest(self.files["b.go"]), [(0, 4)])
        with self.assertRaisesRegex(ValueError, "outside"):
            self.apply(lambda _: True)

    def test_bad_paths(self):
        for name in ("../escape.go", "/absolute", "x/../x", ".git/config", "a//b"):
            with self.assertRaises(ValueError):
                publish({**self.files, name: b""}, self.root, self.targets,
                        self.edits, lambda _: True)

    def test_ambiguous_missing_overlap(self):
        src = "package x\nvar aaa = 1\n"
        for anchors in [["aa"], ["missing"], ["aaa", "a = 1"]]:
            with self.assertRaises(ValueError):
                render(src, [dict(old=x, new="b") for x in anchors], [(0, len(src))])

    def test_original_offsets(self):
        src = "package x\nvar a = 1\nvar b = 2\n"
        text = render(src, [dict(old="a = 1", new="a = 22"),
                            dict(old="b = 2", new="b = 1")], [(0, len(src))])
        self.assertIn("b = 1", text)
