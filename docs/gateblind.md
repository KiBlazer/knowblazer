# P1 blind synthetic holdout corpus

`internal/eval/testdata/gateblind/` is a standalone blind synthetic eval set for the existing `eval` CLI. It was authored without inspecting matching/ranking algorithms, running evaluations, or tuning parameters. It is unrelated to earlier public fixtures and contains no private data.

## Contents

- `cases.jsonl`: 24 cases, all `split: "holdout"`, each with a unique topic.
  - 16 answerable: 8 English and 8 Chinese, balanced as 8 short and 8 conversational queries, covering `identifier` (8), `technical_identifier` compound paths (4), and project-scoped facts (4).
  - 8 `no_answer` near misses (4 English, 4 Chinese) with vocabulary overlapping nearby notes but missing the requested key fact.
- `snapshot/`: synthetic sources under `experience/holdout/<topic>/` and project files under `projects/`. Every `accept` and `forbid` reference points to the case's own topic directory; evidence strings are exact excerpts.
- `provenance.json`: fixed as-of `2026-12-27T12:00:00+08:00`, synthetic declaration, counts, and layout policy.

No case is in `dev`, and no source is shared between topics.

## Structural check

`internal/eval/gateblind_test.go` validates provenance, IDs, holdout split, unique topics, counts, category/language balance, source layout, and exact source/evidence labels via `labels` and `freeze`. It does not run recall or evaluation scoring.

```bash
go test ./internal/eval -run TestGateblindCorpusStructure -count=1
```

To score it later with the existing CLI (not part of corpus construction):

```bash
out=$(mktemp -d)
f=internal/eval/testdata/gateblind
go run ./cmd/knowblazer eval --repo "$f/snapshot" --cases "$f/cases.jsonl" \
  --as-of 2026-12-27T12:00:00+08:00 --split holdout --redaction synthetic --format json > "$out/blind.json"
```
