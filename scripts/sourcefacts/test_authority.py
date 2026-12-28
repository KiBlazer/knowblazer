import json
import unittest
from dataclasses import replace

from authority import Function, relevant, resolve
from anchored import digest
from navigation import ScopeViolation


class AuthorityTest(unittest.TestCase):
    def setUp(self):
        self.data = b'func A() { a() }\nfunc B() { b() }'
        self.snap = {'a.go': self.data}
        self.a = Function('a.go', digest(self.data), 0, 16)
        self.b = replace(self.a, start=17, end=len(self.data))
        self.calls = []

    def run_patch(self, *anchors, decision=True, **kw):
        def approve(request):
            self.calls.append(request)
            return decision

        raw = json.dumps({'edits': [{'file': 'a.go', 'old': s, 'new': 'x()'} for s in anchors]})
        kw.setdefault('granted', {self.a})
        kw.setdefault('reviewable', {self.b})
        return resolve(raw, self.snap, kw.pop('shown', [self.a, self.b]), approve=approve, **kw)

    def test_only_used(self):
        scope, _ = self.run_patch('a()')
        self.assertEqual(scope['a.go'][1], [(0, 16)])
        self.assertFalse(self.calls)

    def test_one_request(self):
        scope, edits = self.run_patch('a()', 'b()', granted=set(), reviewable={self.a, self.b})
        self.assertEqual(len(self.calls), 1)
        self.assertEqual(self.calls[0].functions, {self.a, self.b})
        self.assertEqual(len(scope['a.go'][1]), 2)
        self.assertEqual([e['old'] for e in edits], ['a()', 'b()'])
        for decision in (False, None, 1):
            with self.assertRaises(ScopeViolation):
                self.run_patch('b()', decision=decision)

    def test_no_request(self):
        for anchors, kw in [
            (['b()'], {'reviewable': set()}), (['b()'], {'shown': [self.a]}),
            (['b()'], {'shown': [replace(self.b, sha='stale')]}),
            (['b()'], {'required': [self.a]}), (['b()', 'b()'], {}),
            (['a() }\nfunc B'], {}), (['func'], {}), (['b()'], {'granted': {self.b}}),
            (['b()'], {'shown': [self.a, replace(self.b, start=15)]}),
        ]:
            with self.subTest(anchors=anchors, kw=kw), self.assertRaises(ScopeViolation):
                self.run_patch(*anchors, **kw)
        self.assertFalse(self.calls)

    def test_relevance(self):
        self.assertEqual(relevant('{"relevant":[1]}', {1}), {'relevant': [1]})
        for raw in ('{"edit":[1]}', '{"relevant":[true]}', '{"relevant":[2]}',
                    '{"relevant":[1,1]}', '{"relevant":[1],"read":[]}'):
            with self.assertRaises(ValueError):
                relevant(raw, {1})

    def test_combined_denial(self):
        # A permitted edit cannot smuggle a second, read-only edit.
        with self.assertRaises(ScopeViolation):
            self.run_patch('a()', 'b()', granted=set(), reviewable={self.a})
        self.assertFalse(self.calls)

    def test_replay_grant_not_retained(self):
        raw = '{"edits":[{"file":"a.go","old":"b()","new":"c()"}]}'
        policy = dict(granted=(), reviewable=[self.b])
        with self.assertRaises(ScopeViolation):
            resolve(raw, self.snap, [self.b], **policy)
        scope, edits = resolve(raw, self.snap, [self.b], approve=lambda _: True, **policy)
        self.assertEqual(scope['a.go'][1], [(17, len(self.data))])
        self.assertEqual(edits, json.loads(raw)['edits'])
        with self.assertRaises(ScopeViolation):
            resolve(raw, self.snap, [self.b], **policy)

    def test_pending_request_is_immutable(self):
        self.run_patch('b()')
        request = self.calls[0]
        self.assertEqual(request.changes, (('a.go', 'b()', 'x()'),))
        with self.assertRaises(AttributeError):
            request.functions = frozenset()
        with self.assertRaises(TypeError):
            request.changes[0] = ()
