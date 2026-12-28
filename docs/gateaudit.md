# P1 finalset: blinded synthetic engineering regression set

`internal/eval/testdata/gateaudit/` contains a fresh, independent synthetic regression set for the existing `eval` CLI schema. It is separate from the legacy fixture and `testdata/p1/`.

## Contents

- **24 cases across 24 distinct topics, all `holdout`**.
- **16 answerable**: 8 English and 8 Chinese, balanced across **6 identifier**, **4 path**, and **6 project** facts. Queries are short and conversational; project cases load synthetic `projects/<name>.md` profiles.
- **8 related `no_answer` traps**: 4 English and 4 Chinese. Each asks for a missing fact (`accept` and `forbid` empty) while the note shares strong query vocabulary without containing the answer.
- **1-2 natural notes per topic** under `snapshot/experience/holdout/<topic>/`. Every accept evidence string is an exact substring of its referenced note; every accept/forbid reference stays within the case topic.
- **`provenance.json`**: synthetic origin, independence statement, fixed as-of, corpus summary, and per-topic language/fact metadata.
- Fixed reference time: **`2026-12-27T12:00:00+08:00`**.

## Validation

Structural tests do not invoke recall, scoring, or the eval CLI. They validate the label schema, exact evidence, holdout/topic/source isolation, counts, language/fact balance, short conversational queries, adversarial lexical overlap, provenance, independence from previous fixtures, and malformed mutations using synthetic temporary copies.

```bash
go test ./internal/eval -run TestGateAudit -count=1
```

The set was not used for tuning, algorithm inspection, or eval runs. Future manual CLI use can follow the standard pattern:

```bash
f=internal/eval/testdata/gateaudit
go run ./cmd/knowblazer eval --repo "$f/snapshot" --cases "$f/cases.jsonl" \
  --as-of 2026-12-27T12:00:00+08:00 --split holdout --redaction synthetic --format json
```
