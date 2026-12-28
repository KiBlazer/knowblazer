package projectmap

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/knowblazer/knowblazer/internal/repo"
)

func TestSetListResolveAndClear(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := filepath.Join(t.TempDir(), "memory")
	if err := repo.Init(root); err != nil {
		t.Fatalf("repo.Init() error = %v", err)
	}
	workspace := filepath.Join(t.TempDir(), "work", "project")
	child := filepath.Join(workspace, "src")

	if err := Set(root, workspace, "kiblazer"); err != nil {
		t.Fatalf("Set() error = %v", err)
	}
	mappings, err := List(root)
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(mappings) != 1 || mappings[0].Project != "kiblazer" {
		t.Fatalf("Mappings = %#v", mappings)
	}
	project, ok, err := Resolve(root, child)
	if err != nil {
		t.Fatalf("Resolve() error = %v", err)
	}
	if !ok || project != "kiblazer" {
		t.Fatalf("Resolve() = %q, %v", project, ok)
	}
	if err := Clear(root, workspace); err != nil {
		t.Fatalf("Clear() error = %v", err)
	}
	mappings, err = List(root)
	if err != nil {
		t.Fatalf("List() after clear error = %v", err)
	}
	if len(mappings) != 0 {
		t.Fatalf("Mappings after clear = %#v", mappings)
	}
}

func TestLocalMappingsMigrateAndAreIsolated(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := filepath.Join(t.TempDir(), "memory")
	if err := repo.Init(root); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(root, ".knowblazer", "projects.json")
	original := []byte(`{"mappings":[{"path":"/old/work","project":"old"}]}`)
	if err := os.WriteFile(legacy, original, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Set(root, "/new/work", "new"); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(legacy); err != nil || string(got) != string(original) {
		t.Fatalf("legacy changed: %s, %v", got, err)
	}
	if err := Clear(root, "/old/work"); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := Resolve(root, "/old/work"); err != nil || ok {
		t.Fatalf("legacy mapping resurrected: %v %v", ok, err)
	}
	if got, ok, err := Resolve(root, "/new/work/src"); err != nil || !ok || got != "new" {
		t.Fatalf("resolve = %q %v %v", got, ok, err)
	}
	other := filepath.Join(t.TempDir(), "other")
	if _, ok, err := Resolve(other, "/new/work"); err != nil || ok {
		t.Fatalf("mapping leaked: %v %v", ok, err)
	}
}

func TestResolveUsesDirectoryBoundariesAndMostSpecificMapping(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	if err := Set(root, "/work/app", "app"); err != nil {
		t.Fatal(err)
	}
	if err := Set(root, "/work/app/sub", "sub"); err != nil {
		t.Fatal(err)
	}
	if got, ok, err := Resolve(root, "/work/app/sub/file"); err != nil || !ok || got != "sub" {
		t.Fatalf("resolve = %q %v %v", got, ok, err)
	}
	if _, ok, err := Resolve(root, "/work/app2"); err != nil || ok {
		t.Fatalf("sibling matched: %v %v", ok, err)
	}
	if got, ok, err := Resolve(root, "/work/app/..hidden"); err != nil || !ok || got != "app" {
		t.Fatalf("dot directory = %q %v %v", got, ok, err)
	}
}

func TestResolveProjectExplicitOverrideAndLongestNested(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	workspace := filepath.Join(t.TempDir(), "work", "app")
	child := filepath.Join(workspace, "sub", "src")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "projects"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"app", "sub", "explicit"} {
		if err := os.WriteFile(filepath.Join(root, "projects", name+".md"), []byte("# "+name+"\n\nReal context for "+name+".\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := Set(root, workspace, "app"); err != nil {
		t.Fatal(err)
	}
	if err := Set(root, filepath.Join(workspace, "sub"), "sub"); err != nil {
		t.Fatal(err)
	}

	res := ResolveProject(root, ResolveOptions{Workspace: child})
	if res.Project != "sub" || res.Source != "mapping" || res.MappingPath != canonicalPath(filepath.Join(workspace, "sub")) {
		t.Fatalf("nested resolution = %#v", res)
	}
	if res.ProjectMemory != "active" || len(res.Diagnostics) != 0 {
		t.Fatalf("nested resolution memory/diagnostics = %#v", res)
	}

	res = ResolveProject(root, ResolveOptions{Workspace: child, Project: "explicit"})
	if res.Project != "explicit" || res.Source != "explicit" {
		t.Fatalf("explicit resolution = %#v", res)
	}
}

func TestResolveProjectRespectsNestedGitBoundary(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	outer := filepath.Join(t.TempDir(), "outer")
	nested := filepath.Join(outer, "nested")
	nestedChild := filepath.Join(nested, "src")
	if err := os.MkdirAll(nestedChild, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(nested, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Set(root, outer, "outerproj"); err != nil {
		t.Fatal(err)
	}

	res := ResolveProject(root, ResolveOptions{Workspace: nestedChild})
	if res.Project != "nested" || res.Source != "git-fallback" {
		t.Fatalf("nested git boundary should fall back to nested repo: %#v", res)
	}

	if err := Set(root, nested, "nestedproj"); err != nil {
		t.Fatal(err)
	}
	res = ResolveProject(root, ResolveOptions{Workspace: nestedChild})
	if res.Project != "nestedproj" || res.Source != "mapping" {
		t.Fatalf("nested repo mapping should apply: %#v", res)
	}
}

func TestResolveProjectHandlesLinkedWorktree(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	mainRoot := filepath.Join(t.TempDir(), "main-repo")
	worktree := filepath.Join(t.TempDir(), "feature-wt")
	worktreeChild := filepath.Join(worktree, "src")
	if err := os.MkdirAll(filepath.Join(mainRoot, ".git", "worktrees", "feature"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(worktreeChild, 0o755); err != nil {
		t.Fatal(err)
	}
	gitDir := filepath.Join(mainRoot, ".git", "worktrees", "feature")
	if err := os.WriteFile(filepath.Join(gitDir, "commondir"), []byte("../..\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worktree, ".git"), []byte("gitdir: "+gitDir+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "projects", "mainproj.md"), []byte("# Main\n\nMain project context.\n"), 0o644); err != nil {
		if err := os.MkdirAll(filepath.Join(root, "projects"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "projects", "mainproj.md"), []byte("# Main\n\nMain project context.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := Set(root, mainRoot, "mainproj"); err != nil {
		t.Fatal(err)
	}

	res := ResolveProject(root, ResolveOptions{Workspace: worktreeChild})
	if res.Project != "mainproj" || res.Source != "mapping" || res.MainWorktree != canonicalPath(mainRoot) {
		t.Fatalf("linked worktree mapping resolution = %#v", res)
	}

	// Without a mapping, a linked worktree safely falls back to the main
	// repository name rather than the worktree directory name.
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	res = ResolveProject(root, ResolveOptions{Workspace: worktreeChild})
	if res.Project != "main-repo" || res.Source != "git-fallback" {
		t.Fatalf("linked worktree fallback = %#v", res)
	}
}

func TestResolveProjectReportsStaleAndAmbiguous(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	workspace := filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Set(root, workspace, "oldproj"); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(workspace); err != nil {
		t.Fatal(err)
	}
	res := ResolveProject(root, ResolveOptions{Workspace: workspace})
	if res.Project != "" || res.Source != "mapping" {
		t.Fatalf("stale mapping resolution = %#v", res)
	}
	if !hasDiagnostic(res.Diagnostics, "stale") {
		t.Fatalf("expected stale diagnostic: %#v", res.Diagnostics)
	}
	if _, _, err := Resolve(root, workspace); err != nil {
		t.Fatalf("Resolve stale mapping should stay usable: %v", err)
	}

	// Ambiguous duplicate mappings for one path are not silently chosen.
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ambiguousRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ambiguousRoot, ".knowblazer"), 0o755); err != nil {
		t.Fatal(err)
	}
	mappingPath := filepath.ToSlash(workspace)
	legacy := `{"mappings":[{"path":"` + mappingPath + `","project":"alpha"},{"path":"` + mappingPath + `","project":"beta"}]}`
	if err := os.WriteFile(filepath.Join(ambiguousRoot, ".knowblazer", "projects.json"), []byte(legacy), 0o644); err != nil {
		t.Fatal(err)
	}
	res = ResolveProject(ambiguousRoot, ResolveOptions{Workspace: workspace})
	if res.Source != "ambiguous" || res.Project != "" || !hasDiagnostic(res.Diagnostics, "ambiguous") {
		t.Fatalf("ambiguous resolution = %#v", res)
	}
	if _, _, err := Resolve(ambiguousRoot, workspace); err == nil {
		t.Fatal("Resolve ambiguous mapping should return an error")
	}
	issues, err := Audit(ambiguousRoot)
	if err != nil {
		t.Fatal(err)
	}
	if !hasAuditIssue(issues, "ambiguous") || !hasAuditIssue(issues, "stale") {
		t.Fatalf("audit issues = %#v", issues)
	}
}

func TestAuditReportsMissingAndTemplateProjectMemory(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	workspace := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "projects"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Set(root, workspace, "scaffold"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "projects", "scaffold.md"), []byte(projectScaffoldForTest("Scaffold", workspace)), 0o644); err != nil {
		t.Fatal(err)
	}
	issues, err := Audit(root)
	if err != nil {
		t.Fatal(err)
	}
	if !hasAuditIssue(issues, "template") {
		t.Fatalf("expected template audit issue: %#v", issues)
	}
	if got := ProjectMemoryState(root, "scaffold"); got != "scaffold" {
		t.Fatalf("state = %q, want scaffold", got)
	}
	if got := ProjectMemoryState(root, "missing"); got != "missing" {
		t.Fatalf("state = %q, want missing", got)
	}
	if err := os.WriteFile(filepath.Join(root, "projects", "scaffold.md"), []byte("# Scaffold\n\nReal deployment constraint.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ProjectMemoryState(root, "scaffold"); got != "active" {
		t.Fatalf("state = %q, want active", got)
	}
}

func TestIsTemplateProjectContent(t *testing.T) {
	scaffold := projectScaffoldForTest("Demo", "/tmp/demo")
	for _, content := range []string{scaffold, "# Demo\n", "# Demo\n\nAdd durable project context here.\n", ""} {
		if !IsTemplateProjectContent(content) {
			t.Fatalf("expected template content: %q", content)
		}
	}
	if IsTemplateProjectContent(scaffold + "\nDeploy requires smoke tests.\n") {
		t.Fatal("content with real added text must not be treated as an empty template")
	}
}

func projectScaffoldForTest(title, workspace string) string {
	return "# " + title + "\n\n## Workspace\n\n- Path: " + workspace + "\n\n## Purpose\n\n- Add what this project is for.\n\n## Durable Constraints\n\n- Add constraints future agents must preserve.\n\n## Common Commands\n\n- Add build, test, lint, deploy, and smoke-test commands.\n\n## Operating Notes\n\n- Add recurring debugging, deployment, or environment lessons.\n\n## Open Questions\n\n- Add project-memory gaps worth filling later.\n"
}

func hasDiagnostic(diagnostics []Diagnostic, code string) bool {
	for _, diagnostic := range diagnostics {
		if diagnostic.Code == code {
			return true
		}
	}
	return false
}

func hasAuditIssue(issues []AuditIssue, code string) bool {
	for _, issue := range issues {
		if issue.Code == code {
			return true
		}
	}
	return false
}

func TestProjectFileBoundary(t *testing.T) {
	root := t.TempDir()
	for _, key := range []string{"../other", "a/b", "a\\b", "..", "."} {
		if _, err := ProjectFile(root, key); err == nil {
			t.Fatal(key)
		}
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "projects")); err != nil {
		t.Skip(err)
	}
	if _, err := ProjectFile(root, "test"); err == nil {
		t.Fatal("linked project directory")
	}
}

func TestMissingChildDoesNotInheritProject(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root, parent := t.TempDir(), t.TempDir()
	if err := Set(root, parent, "outer"); err != nil {
		t.Fatal(err)
	}
	opts := ResolveOptions{Workspace: filepath.Join(parent, "gone")}
	for _, r := range []string{root, t.TempDir()} {
		got := ResolveProject(r, opts)
		if got.Project != "" || !hasDiagnostic(got.Diagnostics, "stale") {
			t.Fatalf("%+v", got)
		}
	}
	opts.Project = "override"
	if ResolveProject(root, opts).Project != "override" {
		t.Fatal("lost explicit override")
	}
}
