# Knowblazer V1 product direction

Knowblazer gives coding agents the engineering history they need to make a decision in the current project. Markdown keeps the record readable, and Git can preserve its history. The agent owns the edit, the test run and the decision to act.

## What belongs in memory

Capture a reusable observation when it would change the next investigation. Record the conditions, the conclusion, a way to check it and a source when available. Distinguish a decision from a failed attempt. A verification instruction describes a check. Its presence does not establish that the check passed.

Keep authoritative specifications in their original location. When the repository already explains a rule, prefer a short reference. For cross-version incidents, record the symptom and the boundary that made the earlier fix insufficient. Omit secrets, customer data and transient transcripts.

## Product boundary

| Area | V1 behavior |
|---|---|
| Capture | CLI and MCP use the same format, scanning, quality checks and project resolution. Plain text, Markdown files and daily notes remain available. |
| Retention | Eligible fresh notes can be consolidated. Typed records retain their fields and stay separate. |
| Governance | Respect project scope and explicit lifecycle metadata. Review reports support human decisions. |
| Delivery | Keep the default pack. Offer [selective delivery and source pointers](records.md) on request, with scoped evidence expansion. |
| Execution | The calling agent chooses tools, checks permissions, validates sources and runs tests. Knowblazer never executes a stored verification command. |
| Operations | Users control local files, Git sync and optional integrations. No hosted service or background metrics collection is required. |

## Research closeout

R1 through R10 are closed. Their results inform the product boundary. The R10 paired replay showed inconsistent overall cost and success effects. Two related conversion tasks showed fewer inspections in both runs. Repeating documentation already available in the checkout increased token use in a separate two-task comparison. These samples do not justify enabling a new default.

Keep existing offline evaluation commands and frozen formats reproducible. The process-scoped recall trial remains opt-in. Agent orchestration, general code editing, AST patching, automatic retries and task decomposition stay outside the installed product. No research harness, model dependency or private evaluation data is required for normal use.

## Release decision

V1 is a product milestone. Use the [pilot checklist](pilot.md) before considering changes to default injection. Continue to support plain records and existing integrations. No automatic migration, setup rewrite, release tag or remote sync is part of this milestone.

[Documentation](../README.md) · [Requirements history](../history/requirements-history.md)
