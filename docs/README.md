# Knowblazer Documentation

This directory keeps current product direction separate from historical planning baselines.

## Current Direction

- [Engineering positioning](current/positioning.md) — current engineering/product positioning. Treat this as the primary source for what Knowblazer is becoming.
- [Requirements history](history/requirements-history.md) — timeline of major requirement shifts.

## Historical Baselines

These documents are still useful, but they describe earlier product stages:

- [2026-04-29 P0](history/2026-04-29-p0/) — original private Git-backed engineering memory repo direction.
  - [Product requirements](history/2026-04-29-p0/requirements.md)
  - [MVP spec](history/2026-04-29-p0/mvp-spec.md)
  - [P0 implementation plan](history/2026-04-29-p0/implementation-plan.md)

When documents conflict, prefer the newest current-direction document, then use older docs as historical context.

## Project resolution and memory review

- [Project resolution and diagnostics](projects.md)
- [Controlled recall replay](eval.md#p1-02-controlled-replay)
- [Lifecycle and cross-day review](govern.md)
- [Capture quality](capture-quality.md)
- [Independent synthetic evaluation](eval-p1.md)

## Release boundaries

Project resolution, capture warnings and read-only governance are product features.
The process-scoped recall trial remains opt-in. Do not enable a score threshold
globally based on a fixed regression set. The gate and fact experiments are
offline evaluation only. The Python tools and Go analysis command under
`scripts/sourcefacts` are research harnesses, not dependencies of the installed
CLI or MCP server. Their execution policies never grant access to a checkout.

Before tagging a release run the CI commands, `go test -race ./...`, and check
that removing the trial environment variable restores default retrieval.

## Optional compact delivery

```sh
knowblazer recall "check deployment prerequisites" --project atlas --brief
knowblazer recall "check deployment prerequisites" --project atlas --evidence "$ID"
```

Set `ID` to a bracketed reference from the first command, without
the brackets. MCP `knowblazer_context` accepts the same task and project with
`brief: true`, then `evidence: "<id>"` on a separate call. Use the same history
setting. A changed, out-of-scope or no longer ranked record cannot be fetched
by reference. No caller-supplied path is opened by this interface.

Compact mode retains preferences, principles and project context within their
existing file limits. It omits daily notes and lists ranked references. Only
the top record gets a preview, capped at 640 bytes plus a truncation marker,
when at least half of the unique query terms occur in its body. This is a
display rule, not an answerability score. Check full evidence before acting
on a partial excerpt. Expansion includes a single section within the pack
budget. Use ordinary recall for the normal context or diagnostics.
