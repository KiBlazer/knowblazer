package govern

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, root, rel, content string) string {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		out[filepath.ToSlash(rel)] = string(content)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func findFile(t *testing.T, r Report, path string) File {
	t.Helper()
	for _, f := range r.Lifecycle {
		if f.Path == path {
			return f
		}
	}
	t.Fatalf("file %s not in report", path)
	return File{}
}

func TestLifecycleSourcesSupersedesAndFilters(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "experience/auto/2026-01-01-090000-old.md", "---\nid: old-er\ntitle: Old\ntype: experience\nstatus: \"consolidated\"\ntopic: deploy\nscope: project:alpha\ncaptured_at: \"2026-01-01T09:00:00Z\"\n---\n# Old\n\nUse fast deploy.\n")
	writeFile(t, root, "experience/synthesized/2026-01-03-new.md", "---\nid: new-er\ntitle: New\ntype: experience\nstatus: \"synthesized\"\ntopic: deploy\nscope: project:alpha\ncaptured_at: \"2026-01-03T09:00:00Z\"\nsources:\n  - \"experience/auto/2026-01-01-090000-old.md\"\n  - \"experience/auto/missing.md\"\nsupersedes:\n  - \"old-er\"\n  - \"not-a-real-id\"\n---\n# New\n\nUse slow deploy.\n")
	writeFile(t, root, "experience/legacy.md", "# Legacy\n\nPlain legacy lesson.\n")
	writeFile(t, root, "experience/other/nope.md", "---\ntopic: testing\nscope: project:beta\n---\n# Other\n\nUnrelated.\n")
	// Source references that must not be inspected or accepted.
	writeFile(t, root, "experience/unsafe.md", "---\nsources:\n  - \"../outside.md\"\n  - \"quarantine/secret.md\"\n---\n# Unsafe\n\nBad refs.\n")

	before := snapshot(t, root)
	r, err := Inspect(root, Options{VerifySources: true})
	if err != nil {
		t.Fatal(err)
	}
	after := snapshot(t, root)
	if len(before) != len(after) {
		t.Fatalf("read-only violation: file count changed %d -> %d", len(before), len(after))
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("read-only violation: %s changed", k)
		}
	}
	if !r.ReadOnly || r.AutoMerge || r.ReviewPlan.AutoMerge {
		t.Fatal("report must be read-only and never auto merge")
	}

	old := findFile(t, r, "experience/auto/2026-01-01-090000-old.md")
	if !old.Superseded || old.Lifecycle != "superseded" || old.State != "superseded" {
		t.Fatalf("old should be superseded by explicit ID: %+v", old)
	}
	if len(old.SupersededBy) != 1 || old.SupersededBy[0] != "experience/synthesized/2026-01-03-new.md" {
		t.Fatalf("superseded_by = %v", old.SupersededBy)
	}
	newer := findFile(t, r, "experience/synthesized/2026-01-03-new.md")
	if len(newer.VerifiedSources) != 1 || len(newer.MissingSources) != 1 || len(newer.InvalidSupersedes) != 1 {
		t.Fatalf("source/supersedes checks wrong: %+v", newer)
	}
	legacy := findFile(t, r, "experience/legacy.md")
	if !legacy.Legacy || legacy.Lifecycle != "legacy" || legacy.State != "active" {
		t.Fatalf("legacy file not safe: %+v", legacy)
	}
	unsafe := findFile(t, r, "experience/unsafe.md")
	if len(unsafe.InvalidSources) != 2 {
		t.Fatalf("unsafe invalid sources = %v", unsafe.InvalidSources)
	}
	if len(r.Supersedes.InvalidRefs) != 1 {
		t.Fatalf("invalid supersedes refs = %+v", r.Supersedes.InvalidRefs)
	}

	byTopic, err := Inspect(root, Options{Topic: "testing", VerifySources: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(byTopic.Lifecycle) != 1 || byTopic.Lifecycle[0].Path != "experience/other/nope.md" {
		t.Fatalf("topic filter = %+v", byTopic.Lifecycle)
	}
	byScope, err := Inspect(root, Options{Scope: "alpha", VerifySources: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range byScope.Lifecycle {
		if strings.Contains(f.Path, "other") || f.Path == "experience/legacy.md" {
			t.Fatalf("scope filter leaked %s", f.Path)
		}
	}
}

func TestSupersedesConflictsAndInvalidRefsStaySafe(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "experience/a.md", "---\nid: dup\nstatus: \"synthesized\"\nsupersedes: [\"b\"]\n---\n# A\n\nA body.\n")
	writeFile(t, root, "experience/b.md", "---\nid: b\nstatus: \"synthesized\"\nsupersedes: [\"experience/a.md\"]\n---\n# B\n\nB body.\n")
	writeFile(t, root, "experience/c.md", "---\nid: dup\nstatus: \"synthesized\"\nsupersedes: [\"../escape.md\", \"missing-id\"]\n---\n# C\n\nC body.\n")
	writeFile(t, root, "experience/plain.md", "# Plain\n\nNo metadata.\n")

	r, err := Inspect(root, Options{VerifySources: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"experience/a.md", "experience/b.md"} {
		f := findFile(t, r, path)
		if f.Superseded {
			t.Fatalf("cycle must keep %s active, got %+v", path, f)
		}
	}
	types := map[string]bool{}
	for _, c := range r.Supersedes.Conflicts {
		types[c.Type] = true
	}
	if !types["duplicate_id"] || !types["supersedes_cycle"] {
		t.Fatalf("missing conflicts: %+v", r.Supersedes.Conflicts)
	}
	foundInvalid := false
	for _, ref := range r.Supersedes.InvalidRefs {
		if ref.Path == "experience/c.md" && strings.Contains(ref.Ref, "escape") {
			foundInvalid = true
		}
	}
	if !foundInvalid {
		t.Fatalf("traversal ref not reported invalid: %+v", r.Supersedes.InvalidRefs)
	}
	plain := findFile(t, r, "experience/plain.md")
	if !plain.Legacy || plain.Superseded {
		t.Fatalf("legacy should stay active: %+v", plain)
	}
}

func TestDuplicateGroupingAcrossDaysPreservesProvenance(t *testing.T) {
	root := t.TempDir()
	body := "# Deploy\n\nRun database migrations before deploying the service to staging.\n"
	writeFile(t, root, "experience/auto/2026-02-01-deploy.md", "---\nid: d1\nstatus: \"synthesized\"\ncaptured_at: \"2026-02-01T10:00:00Z\"\nsources:\n  - \"experience/auto/source-one.md\"\n---\n"+body)
	writeFile(t, root, "experience/auto/source-one.md", "source one\n")
	writeFile(t, root, "experience/synthesized/2026-02-02-deploy.md", "---\nid: d2\nstatus: \"synthesized\"\ncaptured_at: \"2026-02-02T10:00:00Z\"\nsources:\n  - \"experience/auto/source-one.md\"\n  - \"experience/auto/source-two.md\"\n---\n"+body)
	writeFile(t, root, "experience/auto/source-two.md", "source two\n")
	writeFile(t, root, "experience/unique.md", "---\ncaptured_at: \"2026-02-03T10:00:00Z\"\n---\n# Unique\n\nCompletely different networking note about packet capture.\n")

	r, err := Inspect(root, Options{VerifySources: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.ReviewPlan.Groups) != 1 {
		t.Fatalf("groups = %+v", r.ReviewPlan.Groups)
	}
	g := r.ReviewPlan.Groups[0]
	if !g.CrossDay || len(g.Members) != 2 || len(g.Days) != 2 || g.AutoMerge || g.Action != "review_only" {
		t.Fatalf("unexpected group: %+v", g)
	}
	if strings.Join(g.Provenance, ",") != "experience/auto/source-one.md,experience/auto/source-two.md" {
		t.Fatalf("provenance = %v", g.Provenance)
	}
	if len(r.ReviewPlan.Items) == 0 || r.ReviewPlan.Items[0].Type != "duplicate_group" {
		t.Fatalf("review plan items = %+v", r.ReviewPlan.Items)
	}
	// Duplicate groups are advisory only: no merge file or edits may appear.
	if _, err := os.Stat(filepath.Join(root, "experience", "merged.md")); !os.IsNotExist(err) {
		t.Fatal("unexpected merge artifact")
	}
}

func TestDoNotMergeOrSupersedeAcrossScopes(t *testing.T) {
	root := t.TempDir()
	body := "# Restart\n\nAlways restart the polling worker after deploying the agent."
	writeFile(t, root, "experience/2026-03-01-old.md", "---\nid: old\nstatus: active\ntopic: workers\nscope: project:app\nverified: true\n---\n"+body)
	writeFile(t, root, "experience/2026-03-02-other.md", "---\nid: next\nsupersedes: old\ntopic: workers\nscope: project:app2\n---\n"+body)
	r, err := Inspect(root, Options{})
	if err != nil || r.Summary.Conflicts != 1 || r.Summary.DuplicateGroups != 0 || r.Summary.Superseded != 0 {
		t.Fatalf("%v %+v", err, r.Summary)
	}
	r, err = Inspect(root, Options{Scope: "app"})
	if err != nil || len(r.Lifecycle) != 1 || r.Lifecycle[0].Verification != "true" {
		t.Fatalf("%v %+v", err, r.Lifecycle)
	}
}

func TestSourceParentSymlinkIsInvalid(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	writeFile(t, outside, "item.md", "test")
	if err := os.Symlink(outside, filepath.Join(root, "projects")); err != nil {
		t.Skip(err)
	}
	if state, _ := verifyRepoRef(root, "projects/item.md"); state != "invalid" {
		t.Fatal(state)
	}
}

func TestLineageIsNotDuplicateAndMissingSourceNeedsReview(t *testing.T) {
	root := t.TempDir()
	body := "# Runbook\n\nUse the internal queue observer to verify the deploy job."
	writeFile(t, root, "experience/origin.md", body)
	writeFile(t, root, "experience/new.md", "---\nstatus: synthesized\nsources: [experience/origin.md, experience/missing.md]\n---\n"+body)
	writeFile(t, root, "experience/withdrawn.md", "---\nstatus: revoked\n---\n"+body)
	r, err := Inspect(root, Options{VerifySources: true})
	if err != nil || r.Summary.Active != 2 || r.Summary.DuplicateGroups != 0 || r.Summary.ReviewItems != 1 || r.ReviewPlan.Items[0].Type != "source_missing" {
		t.Fatalf("%v %+v", err, r.Summary)
	}
}

func TestCurrentVisibilityRules(t *testing.T) {
	files := map[string]string{
		"a":         "---\nid: A\nsupersedes: B\n---\n",
		"b":         "---\nid: B\nsupersedes: A\n---\n",
		"foreign":   "---\nscope: project:other\n---\n",
		"blocked":   "---\nvalidity: expired\nstatus: fresh\n---\n",
		"old":       "---\nid: previous\n---\n",
		"example":   "---\ntitle: test\n---\nSupersedes: previous\n",
		"withdrawn": "---\nstatus: revoked\nsupersedes: previous\n---\n",
	}
	for _, history := range []bool{true, false} {
		m := Current(files, "atlas", history)
		if m["a"].Hidden || m["b"].Hidden || m["a"].Warning == "" || !m["foreign"].Hidden || m["blocked"].Hidden == history || m["old"].Hidden {
			t.Fatal(m)
		}
	}
}

func TestPlainStatusAndLegacyReplacement(t *testing.T) {
	docs := map[string]string{"experience/old.md": "# Earlier recommendation", "experience/new.md": "---\nsupersedes: old.md\n---\n# Updated"}
	if !Current(docs, "", false)["experience/old.md"].Hidden {
		t.Fatal("legacy path replacement ignored")
	}
	if !Fresh("---\nstatus: fresh\n---\nbody") || Fresh("---\nstatus: consolidated\n---\nexample status: \"fresh\"") {
		t.Fatal("status must use metadata")
	}
}
