package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setupGovernRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".knowblazer"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".knowblazer", "config.json"), []byte(`{"version":1,"memory_repo":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	write := func(rel, content string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("experience/auto/2026-03-01-a.md", "---\nid: old\ntopic: deploy\nscope: project:alpha\nstatus: \"consolidated\"\ncaptured_at: \"2026-03-01T09:00:00Z\"\n---\n# Deploy\n\nRun migrations before deploy.\n")
	write("experience/synthesized/2026-03-02-b.md", "---\nid: new\ntopic: deploy\nscope: project:alpha\nstatus: \"synthesized\"\ncaptured_at: \"2026-03-02T09:00:00Z\"\nsupersedes: [\"old\"]\n---\n# Deploy\n\nRun migrations before deploy.\n")
	write("experience/auto/2026-03-03-c.md", "---\ntopic: testing\nscope: project:beta\nstatus: \"fresh\"\n---\n# Test\n\nA different testing note.\n")
	return root
}

func TestGovernTopLevelCLIReadOnlyJSONAndFilters(t *testing.T) {
	root := setupGovernRepo(t)
	beforeEntries, _ := os.ReadDir(filepath.Join(root, "experience", "auto"))
	var stdout, stderr bytes.Buffer
	code := Run([]string{"govern", "--repo", root, "--json", "--topic", "deploy", "--verify-sources"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("code=%d stderr=%s", code, stderr.String())
	}
	var report struct {
		ReadOnly  bool `json:"read_only"`
		AutoMerge bool `json:"auto_merge"`
		Summary   struct {
			Total      int `json:"total"`
			Superseded int `json:"superseded"`
		} `json:"summary"`
		Lifecycle []struct {
			Path       string `json:"path"`
			Superseded bool   `json:"superseded"`
		} `json:"lifecycle"`
		ReviewPlan struct {
			AutoMerge bool  `json:"auto_merge"`
			Groups    []any `json:"groups"`
		} `json:"review_plan"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, stdout.String())
	}
	if !report.ReadOnly || report.AutoMerge || report.ReviewPlan.AutoMerge {
		t.Fatal("JSON must be read-only and never auto merge")
	}
	if report.Summary.Total != 2 || len(report.Lifecycle) != 2 {
		t.Fatalf("topic filter failed: %+v\n%s", report.Summary, stdout.String())
	}
	afterEntries, _ := os.ReadDir(filepath.Join(root, "experience", "auto"))
	if len(beforeEntries) != len(afterEntries) {
		t.Fatal("govern changed repository files")
	}
	if report.Summary.Superseded != 1 || len(report.ReviewPlan.Groups) != 0 {
		t.Fatalf("expected no duplicate for resolved replacement, got %d", len(report.ReviewPlan.Groups))
	}
}

func TestGovernTextHelpAndErrors(t *testing.T) {
	root := setupGovernRepo(t)
	var stdout, stderr bytes.Buffer
	if code := runGovern([]string{"--repo", root, "--topic", "deploy"}, &stdout, &stderr); code != 0 {
		t.Fatalf("code=%d stderr=%s", code, stderr.String())
	}
	text := stdout.String()
	for _, want := range []string{"read-only", "Experience Lifecycle", "Source Verification", "Supersedes", "Cross-day Review Plan", "never auto-merge", "No automatic merge", "experience/auto/2026-03-01-a.md"} {
		if !strings.Contains(text, want) {
			t.Fatalf("text output missing %q:\n%s", want, text)
		}
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"govern", "--help"}, &stdout, &stderr); code != 0 || !strings.Contains(strings.ToLower(stdout.String()), "never writes") {
		t.Fatalf("help code=%d out=%s", code, stdout.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"govern", "--bogus"}, &stdout, &stderr); code != 2 {
		t.Fatalf("unknown flag code=%d", code)
	}
	stdout.Reset()
	stderr.Reset()
	if code := Run([]string{"govern", "plan", "--repo", root}, &stdout, &stderr); code != 0 || strings.Contains(stdout.String(), "Experience Lifecycle:") {
		t.Fatalf("plan action output wrong: %s", stdout.String())
	}
	// Top-level help mentions govern.
	stdout.Reset()
	if code := Run([]string{"help"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "govern") {
		t.Fatalf("help missing govern: %s", stdout.String())
	}
}
