import unittest

from navigation import Index, align, locate, patch, selection


class NavigationTest(unittest.TestCase):
    def test_expand(self):
        catalog = {'1': ('a.go', 'runRecall', 'body'), '2': ('b.go', 'Serve', 'code')}
        index = Index(catalog, 'recall')
        text, ids = index.show()
        self.assertIn('b.go', text)
        self.assertNotIn('code', text)
        self.assertEqual(ids, {1})
        request = selection('{"expand":[2]}', ids, len(index.groups))
        self.assertEqual(index.show(request['expand'])[1], {1, 2})
        self.assertEqual(selection('```json\n{"edit":[1]}\n```', ids), {'edit': [1]})

    def test_invalid(self):
        for raw in ('{"edit":[true]}', '{"edit":[2]}', '{"edit":[]}', '{"edit":[1],"read":[1]}',
                    '{"edit":[1],"edit":[1]}', '{"edit":[1]}{}', '{"expand":[1]}',
                    '{"edit":[1,2,3,4,5,6]}', '<tool>{"edit":[1]}</tool>'):
            with self.subTest(raw=raw), self.assertRaises(ValueError):
                selection(raw, {1})

    def test_patch(self):
        raw = '{"edits":[{"file":"a","old":"a","new":"b"}]}'
        self.assertEqual(patch(raw, {'a'})[0]['new'], 'b')
        for names in ({'b'}, {'a', 'b'}):
            with self.assertRaises(ValueError):
                patch(raw, names)

    def test_alignment(self):
        old = 'foo()\n  return 0'
        real = 'foo()\n\treturn 0'
        source = 'log("use `init`")\n' + real
        self.assertEqual(align(source, old, [(0, len(source))]), real)
        for s in (real + '\nfoo()\nreturn 0', '`' + real + '`', '/*' + real + '*/',
                  real.replace('return', 'returns'), real.replace('foo()', 'foo( )')):
            with self.subTest(s=s), self.assertRaises(ValueError):
                align(s, old, [(0, len(s))])
        with self.assertRaises(ValueError):
            align(source, old, [(0, 4)])

    def test_protocol_budget(self):
        index = Index({'1': ('a.go', 'Serve', 'body')}, 'unknown')
        calls = []
        answers = iter(['bad', '{"expand":[1]}', '{"edit":[1]}'])

        def ask(text, expand, retry):
            calls.append((expand, retry))
            return next(answers)

        self.assertEqual(locate(index, ask), {'edit': [1]})
        self.assertEqual(calls, [(True, False), (True, True), (False, False)])
        with self.assertRaises(ValueError):
            locate(index, lambda *_: '{"expand":[1]}')


class ExecutionTest(unittest.TestCase):
    def test_required(self):
        from navigation import scoped_patch
        raw = '{"edits":[{"file":"a","old":"a","new":"b"}]}'
        allowed = {'a': object(), 'b': object()}
        subset, edits = scoped_patch(raw, allowed, required={'a'})
        self.assertIs(subset['a'], allowed['a'])
        self.assertNotIn('b', subset)
        self.assertEqual(len(edits), 1)
        for required in ({'b'}, {'a', 'c'}):
            with self.assertRaises(ValueError):
                scoped_patch(raw, allowed, required=required)
        with self.assertRaises(ValueError):
            scoped_patch(raw, {'b': None}, required=())

    def test_call(self):
        from navigation import CallIndex
        idx = CallIndex({'1': ('a.go', 'Serve', 'func Serve(){recall.Generate(x)}'),
                         '2': ('a.go', 'Other', 'func Other(){/*recall.Generate()*/ log("recall()")}')},
                        'recall options')
        text, visible = idx.show()
        self.assertEqual(visible, {1})
        self.assertIn('Serve->recall.Generate', text)

    def test_budget(self):
        from navigation import Budget, BudgetStop
        budget = Budget(10, 6)
        self.assertEqual(budget.request('locate', '', lambda n: ('ok', 5)), 'ok')
        with self.assertRaises(BudgetStop):
            budget.request('patch', '', lambda n: ('over', n+1))
        self.assertEqual((budget.used, budget.patch_used), (11, 6))
        with self.assertRaises(BudgetStop):
            budget.request('locate', '', lambda n: self.fail())
        for n in (0, True, None, -1, 8):
            with self.assertRaises(BudgetStop):
                Budget(10, 6).request('patch', '', lambda _: ('', n))
        with self.assertRaises(BudgetStop):
            Budget(10, 6, max_bytes=2).request('patch', '中', lambda _: self.fail())
        b = Budget(100, 10, max_calls=1)
        b.request('patch', '', lambda _: ('bad', 10))
        with self.assertRaises(BudgetStop):
            b.request('locate', '', lambda _: self.fail())

    def test_read_only_violation_is_terminal(self):
        from navigation import checked_request, scoped_patch
        calls = []

        def send(retry):
            calls.append(retry)
            return '{"edits":[{"file":"read.go","old":"x","new":"y"}]}'

        with self.assertRaises(ValueError):
            checked_request(send, lambda raw: scoped_patch(raw, {'edit.go': 1}, required=()))
        self.assertEqual(calls, [False])
