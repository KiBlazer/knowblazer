# P1-01 Project Resolution

Knowblazer now uses one project resolution path for CLI `recall`, `status`, `project explain`, and MCP `knowblazer_context`, `knowblazer_remember`, and `knowblazer_status`.

## Resolution Order

1. Explicit `--project` / MCP `project` override.
2. Longest directory-boundary mapping under `projects.json`, bounded by the nearest Git repository boundary. An outer repository mapping does not leak into a nested repository.
3. Linked worktrees resolve through the main worktree mapping or main repository name.
4. Safe fallback to the Git root name, then the workspace directory name.

CLI `recall` accepts `--workspace <dir>` (and `--path <dir>`) to resolve a workspace other than the current directory. MCP tools use the `workspace` argument. Symlinked paths are canonicalized for matching.

## Diagnostics

- `knowblazer project resolve --workspace .` prints the resolved name alone. Unresolved or invalid names exit with status 1. Ambiguous mappings, unreadable mapping stores and stale workspace paths suppress implicit selection. A missing project file still leaves the mapped name available.

- Stale mappings (missing workspace path or missing project memory) and ambiguous duplicate mappings are reported instead of silently choosing arbitrary context.
- `knowblazer project explain [--workspace <dir>] [--project <name>] [--repo <path>]` shows workspace, resolved project, source (`explicit`, `mapping`, `git-fallback`, `directory-fallback`, or `ambiguous`), mapping, Git/worktree root, project memory state, and diagnostics.
- `knowblazer doctor projects [--repo <path>]` audits mappings for stale paths, ambiguous duplicates, missing project files, and empty project templates. The default `doctor` command includes these project checks too.

## Empty Project Templates

`recall` skips generated project scaffolds and empty template project files. Once real project content is added, the file is included normally.
