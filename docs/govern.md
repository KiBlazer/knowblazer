# P1-03 and P1-05 Experience Governance (Read-Only Lifecycle + Cross-Day Review Plan)

`knowblazer govern` is a read-only inspection command for existing files under
`experience/`. It never writes, renames, deletes, merges, or commits memory.

## Usage

```bash
knowblazer govern [lifecycle|review|all] --repo <vault> \
  [--topic <topic>] [--scope <scope>] \
  [--verify-sources|--no-verify-sources] [--json]
```

- `lifecycle` / `review` narrow the report; default is `all`.
- `--topic` and `--scope` optionally filter the reported files after reading
  metadata (`topic(s)`, `scope(s)`, `project`, exact case-insensitive matches).
- Source verification checks path-like provenance from front matter
  (`source`/`sources`) and body `Source:` lines against the repository.
  Missing, escaping, absolute, and `quarantine/` references are reported as
  missing/invalid and are never read.
- `supersedes` supports explicit front matter `id` values or repository-relative
  experience paths. Unresolved/invalid references are reported. Duplicate IDs,
  ambiguous references, self-links, and cycles are conflicts; cycle members stay
  active so conflicting lineage never hides memory. Files with no metadata are
  treated as safe active legacy files.
- Duplicate grouping compares normalized bodies across files and reports
  cross-day groups with each member's day, lifecycle, and provenance. Groups are
  advisory only (`review_only`, `auto_merge: false`); no automatic merge occurs.

JSON output (`--json`) exposes `read_only`, `auto_merge: false`, `summary`,
`lifecycle`, `sources`, `supersedes`, `review_plan`, and `issues`.

### Interpretation

The optional front matter fields below describe one revision. Use simple scalars or lists.
The parser supports a subset of YAML. Keep IDs unique across the repository.

```markdown
---
id: deploy-v2
topic: deploy
scope: project:atlas
status: active
verified: true
source: experience/auto/check.md
supersedes: deploy-v1
date: 2026-04-18
---
```

A verified source means a repository file exists. Verification metadata is an author's
claim. Neither proves a statement is true. Symbolic links in source paths are rejected.
Declared scope and topic must agree for replacement and duplicate review. A scope
filter such as `atlas` also matches `project:atlas`. Unknown metadata cannot establish
project isolation. Review legacy groups manually. Revoked or expired entries and
direct source relationships are excluded from duplicate comparisons. Run this on
trusted local snapshots. Reports include private paths, titles and source details.

The command only reports decisions. It does not mutate the retrieval configuration,
the existing same-day consolidation process, or the underlying notes.

## Current experience and historical lookup

CLI and MCP remember now store a project when explicitly selected, mapped,
or identified by a Git root. Directory-only guesses are not persisted. Daily
notes remain separate. Existing flat Markdown front matter keeps its values.
The capture path fills missing origin, timestamp, status and scan level. An
explicit scope on an imported note takes precedence over an inferred project.

```sh
knowblazer remember "Use the release checklist before rollout" --project atlas
knowblazer recall "release checklist" --project atlas
knowblazer recall "release checklist" --project atlas --history
```

A simple example for a manually curated replacement follows.

```yaml
---
id: atlas.release.2
project: atlas
topic: release
status: active
verification: tested
supersedes: atlas.release.1
---
```

Use matching topic and project declarations on both records. Only explicit
front matter links are authoritative for recall. References in the body are
review hints. An unambiguous same-context replacement hides its predecessor
from current recall. Cycles stay visible with a warning. Explicit project
boundaries apply even with CLI `--history` or MCP `history: true`. Unscoped
legacy notes remain eligible. Historical mode still ranks and limits results.
Use `validity: revoked` or `validity: expired` to retire a record independently
of its processing status. Verification metadata does not imply current validity.

Automatic clustering separates projects. Notes with explicit identity, topic,
scope, replacement or verification metadata stay standalone to avoid losing
metadata. No bulk rewrite is required. These rules apply to experience recall,
not to broad repository search, daily notes, or the project document itself.
