# V1 pilot and release checks

## Current decision

Keep typed capture and pointer delivery opt-in. Keep the installed agent instructions and ordinary recall behavior unchanged. A single development task cannot establish a general benefit.

The first pilot used the actual CLI and MCP pointer compatibility test change in three separate working copies. Pi used DeepSeek-Flash with high reasoning, the same test request and a 12-tool budget. An example decision in an isolated memory repository described the existing scope and stale-evidence requirements. It was written specifically for this exercise. The pointer included a source label. Automatic evidence expansion was disabled.

|Input|Returned memory bytes|Agent tokens|Outcome|
|---|---:|---:|---|
|Empty|0|162061|No patch before the tool limit|
|Pointer|122|56486|New assertions passed|
|Selective|674|51719|New assertions passed|

Use the figures to check the integration only. The empty arm passed the original test without adding assertions and counts as incomplete. The pointer delivered fewer bytes and used more total tokens than selective delivery. The final repository includes a reviewed version of the pointer test. The published examples contain no task logs or private source paths.

## Continuing the pilot

1. Pick an authorized engineering task before checking recall results. Classify it as a known failure, a related new task, a documented decision or a task without a relevant precedent. Keep new tasks separate from replayed ones.
2. Record the intended behavior, acceptance command, side effects to avoid and whether a code change is needed. Use the same clean input, agent tools and budget for each arm. Keep any mandatory instructions active in all arms. Only vary optional experience delivery.
3. Compare no optional experience, a [pointer](records.md) and selective delivery. Rotate the order. Allow explicit expansion with the original query. Include its cost and check whether the original document was read again.
4. Verify the resulting patch independently. Test failures and early exits remain in the denominator. Include invalid input, state after failure and unchanged behavior outside the target. Treat a passing pre-existing test alone as insufficient for a requested change.
5. Keep an anonymous local tally per task and mode. Record success, regression, evidence expansion count, repeated inspections, verification run, returned bytes and agent-reported total tokens. Mark missing usage as unknown. Keep prompts, paths, source, replies and identifiers out of shared reports. Knowblazer does not start background collection.

Review by project and task class. Report paired gains and losses and variability across repeated attempts. Reconsider automatic delivery only when independent projects show repeatable task gains or lower end-to-end cost without new regressions, project leaks or unintended changes.

## Engineering checks

Before distribution, run the repository CI checks and the race suite. Verify ordinary notes, daily notes, typed records, project isolation, duplicate ties, required context, stale evidence and rollback. Verify that no private pilot data, model credentials or experiment binaries are included. Leave the trial environment variable unset. Release tags and installation are separate operator actions.
