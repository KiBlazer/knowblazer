# P1-04 Capture Quality Checks

Shared capture in `internal/capture` runs privacy-safe quality checks for both CLI (`remember`, `memory capture`) and MCP (`knowblazer_remember`, `knowblazer_capture`) flows.

## Checks

- `low_information`: the body has too few distinct informative terms or too little text. Add concrete context, steps, or outcomes.
- `unverified`: explicit uncertainty markers (`unverified`, `unconfirmed`, `needs verification`, `verify later`, etc.) or `verified: false` front matter. Add evidence/source or mark the note `verified: true` in front matter.
- `exact_duplicate` / `similar_duplicate`: normalized body content matches, or has high token overlap with, an existing Markdown memory under experience or inbox. The Go API retains a relative reference internally. CLI and MCP omit it.

Reasons never include raw note content, snippets, or secret values. Duplicate scanning skips `.git`, `.knowblazer`, `quarantine/`, `recall/`, and `inbox/rejected/`.

## Advisory (default)

In advisory mode capture still writes the note. Findings are returned on `capture.Result.Issues` (fields: `code`, `reason`, internal `Reference`) for callers to display or log.

## Strict rejection before mutation

Enable strict rejection per call with:

```go
capture.WithOptions(root, source, capture.Options{
    AutoPromote:   true,
    Origin:        "mcp:remember",
    StrictQuality: true,
})
```

For existing CLI/MCP paths that do not pass options, set `KNOWBLAZER_CAPTURE_STRICT=1` (also accepts `true`, `yes`, `on`). When any quality issue exists, capture returns a `*capture.QualityError` and the partially populated `Result` with `Issues`, without creating target directories or files.

CLI warnings go to stderr. MCP returns structured issues. Checks are heuristic
and scan readable Markdown in experience and inbox on each capture. Similarity
uses a token Jaccard threshold of 0.85 across the library, so separate projects
may share valid instructions. Leave strict mode off until reviewed. Daily entries
and sensitive-content handling follow their existing paths.

Run `go test ./internal/capture -run '^$' -bench QualityScan -benchmem`
to measure a complete no-match scan on synthetic short documents at 1k,
5k and 10k files. The check is linear in library content, with no persistent
index. This measures the check alone, not end-to-end capture latency.
