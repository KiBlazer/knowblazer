package capture

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/knowblazer/knowblazer/internal/repo"
)

func newRepo(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "memory")
	if err := repo.Init(root); err != nil {
		t.Fatalf("repo.Init() error = %v", err)
	}
	return root
}

func writeSource(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write source: %v", err)
	}
	return path
}

func issueCodes(issues []Issue) []string {
	codes := make([]string, 0, len(issues))
	for _, issue := range issues {
		codes = append(codes, issue.Code)
	}
	return codes
}

func hasIssue(issues []Issue, code string) bool {
	for _, issue := range issues {
		if issue.Code == code {
			return true
		}
	}
	return false
}

func TestQualityAdvisoryLowInformationStillCaptures(t *testing.T) {
	root := newRepo(t)
	source := writeSource(t, "thin.md", "# Memory\n\nok\n")

	result, err := MarkdownAuto(root, source)
	if err != nil {
		t.Fatalf("MarkdownAuto() error = %v", err)
	}
	if _, err := os.Stat(result.Path); err != nil {
		t.Fatalf("advisory capture should still write a file: %v", err)
	}
	if !hasIssue(result.Issues, CodeLowInformation) {
		t.Fatalf("issues = %+v, want %s", result.Issues, CodeLowInformation)
	}
	for _, issue := range result.Issues {
		if !strings.Contains(strings.ToLower(issue.Reason), "add") && issue.Code == CodeLowInformation {
			t.Fatalf("low-information reason not actionable: %q", issue.Reason)
		}
	}
}

func TestQualityUnverifiedReasonDoesNotLeakContent(t *testing.T) {
	root := newRepo(t)
	marker := "private-marker-9f3b"
	source := writeSource(t, "unverified.md", "# Deploy\n\nThis unverified deploy process uses "+marker+" before release.\n")

	result, err := MarkdownAuto(root, source)
	if err != nil {
		t.Fatalf("MarkdownAuto() error = %v", err)
	}
	if !hasIssue(result.Issues, CodeUnverified) {
		t.Fatalf("issues = %+v, want %s", result.Issues, CodeUnverified)
	}
	for _, issue := range result.Issues {
		if strings.Contains(issue.Reason, marker) || strings.Contains(issue.Reference, marker) {
			t.Fatalf("quality issue leaked content: %+v", issue)
		}
	}
}

func TestQualityVerifiedMarkerSuppressesUnverifiedIssue(t *testing.T) {
	root := newRepo(t)
	source := writeSource(t, "verified.md", "---\nverified: true\n---\n\n# Deploy\n\nThis unverified-looking wording is backed by the release checklist run.\n")

	result, err := MarkdownAuto(root, source)
	if err != nil {
		t.Fatalf("MarkdownAuto() error = %v", err)
	}
	if hasIssue(result.Issues, CodeUnverified) {
		t.Fatalf("verified front matter should suppress unverified issue: %+v", result.Issues)
	}
}

func TestQualityDetectsExactDuplicateWithReference(t *testing.T) {
	root := newRepo(t)
	existingRel := "experience/auto/existing.md"
	existingPath := filepath.Join(root, filepath.FromSlash(existingRel))
	if err := os.MkdirAll(filepath.Dir(existingPath), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	body := "# Deploy\n\nAlways run smoke tests before production release.\n"
	if err := os.WriteFile(existingPath, []byte("---\ntitle: \"Deploy\"\n---\n\n"+body), 0o644); err != nil {
		t.Fatalf("write existing: %v", err)
	}
	source := writeSource(t, "duplicate.md", body)

	result, err := MarkdownAuto(root, source)
	if err != nil {
		t.Fatalf("MarkdownAuto() error = %v", err)
	}
	if !hasIssue(result.Issues, CodeExactDuplicate) {
		t.Fatalf("issues = %+v, want %s", result.Issues, CodeExactDuplicate)
	}
	for _, issue := range result.Issues {
		if issue.Code == CodeExactDuplicate && issue.Reference != existingRel {
			t.Fatalf("duplicate reference = %q, want %q", issue.Reference, existingRel)
		}
	}
	if _, err := os.Stat(result.Path); err != nil {
		t.Fatalf("advisory duplicate should still capture: %v", err)
	}
}

func TestQualityDetectsSimilarDuplicate(t *testing.T) {
	root := newRepo(t)
	existingPath := filepath.Join(root, "experience", "auto", "existing.md")
	if err := os.MkdirAll(filepath.Dir(existingPath), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	existing := "# Deploy\n\nAlways run smoke tests before production release.\n"
	if err := os.WriteFile(existingPath, []byte(existing), 0o644); err != nil {
		t.Fatalf("write existing: %v", err)
	}
	source := writeSource(t, "similar.md", "# Deploy\n\nAlways run smoke tests before every production release.\n")

	result, err := MarkdownAuto(root, source)
	if err != nil {
		t.Fatalf("MarkdownAuto() error = %v", err)
	}
	if !hasIssue(result.Issues, CodeSimilarDuplicate) {
		t.Fatalf("issues = %+v, want %s", result.Issues, CodeSimilarDuplicate)
	}
	if hasIssue(result.Issues, CodeExactDuplicate) {
		t.Fatalf("similar content misclassified as exact: %+v", result.Issues)
	}
}

func TestQualityStrictRejectsBeforeMutation(t *testing.T) {
	root := newRepo(t)
	source := writeSource(t, "thin.md", "# Memory\n\nok\n")

	result, err := WithOptions(root, source, Options{AutoPromote: true, StrictQuality: true})
	if err == nil {
		t.Fatal("strict capture error = nil, want rejection")
	}
	var qualityErr *QualityError
	if !errors.As(err, &qualityErr) {
		t.Fatalf("error = %T %v, want *QualityError", err, err)
	}
	if len(result.Issues) == 0 || !hasIssue(result.Issues, CodeLowInformation) {
		t.Fatalf("result issues = %+v, want low_information", result.Issues)
	}
	if result.Path != "" {
		t.Fatalf("rejected capture path = %q, want empty", result.Path)
	}
	if entries, readErr := os.ReadDir(filepath.Join(root, "experience", "auto")); readErr == nil {
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".md") && entry.Name() != "README.md" {
				t.Fatalf("strict rejection wrote target file: %s", entry.Name())
			}
		}
	}
	if entries, readErr := os.ReadDir(filepath.Join(root, "inbox")); readErr == nil {
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".md") && entry.Name() != "README.md" {
				t.Fatalf("strict rejection wrote inbox file: %s", entry.Name())
			}
		}
	}
}

func TestQualityStrictErrorDoesNotLeakContent(t *testing.T) {
	root := newRepo(t)
	marker := "private-marker-strict-7c1"
	body := "# Deploy\n\nThis unverified deploy uses " + marker + " before release.\n"
	existingPath := filepath.Join(root, "experience", "auto", "existing.md")
	if err := os.MkdirAll(filepath.Dir(existingPath), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(existingPath, []byte(body), 0o644); err != nil {
		t.Fatalf("write existing: %v", err)
	}
	source := writeSource(t, "duplicate.md", body)

	_, err := WithOptions(root, source, Options{AutoPromote: true, StrictQuality: true})
	if err == nil {
		t.Fatal("strict duplicate error = nil, want rejection")
	}
	if strings.Contains(err.Error(), marker) {
		t.Fatalf("strict error leaked content: %v", err)
	}
}

func TestQualityStrictAllowsCleanCapture(t *testing.T) {
	root := newRepo(t)
	source := writeSource(t, "clean.md", "# Deploy\n\nRun the full smoke test suite before every production release.\n")

	result, err := WithOptions(root, source, Options{AutoPromote: true, StrictQuality: true})
	if err != nil {
		t.Fatalf("strict clean capture error = %v", err)
	}
	if len(result.Issues) != 0 {
		t.Fatalf("clean capture issues = %+v, want none", result.Issues)
	}
	if _, err := os.Stat(result.Path); err != nil {
		t.Fatalf("clean capture file missing: %v", err)
	}
}

func TestQualityDuplicateScanSkipsUnrelatedAndRejected(t *testing.T) {
	root := newRepo(t)
	body := "# Deploy\n\nAlways run smoke tests before production release.\n"
	for _, rel := range []string{"other/ignored.md", "inbox/rejected/2026-01-01/rejected.md"} {
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatalf("write excluded note: %v", err)
		}
	}
	source := writeSource(t, "fresh.md", body)

	result, err := MarkdownAuto(root, source)
	if err != nil {
		t.Fatalf("MarkdownAuto() error = %v", err)
	}
	if hasIssue(result.Issues, CodeExactDuplicate) || hasIssue(result.Issues, CodeSimilarDuplicate) {
		t.Fatalf("excluded paths should not create duplicate issues: %+v (%v)", result.Issues, issueCodes(result.Issues))
	}
}

func BenchmarkQualityScan(b *testing.B) {
	for _, count := range []int{1000, 5000, 10000} {
		b.Run(strconv.Itoa(count), func(b *testing.B) {
			root := b.TempDir()
			folder := filepath.Join(root, "experience")
			if err := os.Mkdir(folder, 0700); err != nil {
				b.Fatal(err)
			}
			for n := 0; n < count; n++ {
				id := strconv.Itoa(n)
				if err := os.WriteFile(filepath.Join(folder, id+".md"), []byte("Verify project release "+id+" with the isolated smoke test."), 0600); err != nil {
					b.Fatal(err)
				}
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				qualityIssues(root, []byte("Inspect the deployment configuration and rollback after failure."))
			}
		})
	}
}

func TestFillMetadataWithoutClobbering(t *testing.T) {
	root := newRepo(t)
	f := filepath.Join(t.TempDir(), "test.md")
	for _, sep := range []string{"\n", "\r\n"} {
		raw := strings.ReplaceAll("---\ntopic: build\nsource: manual\n---\n# Build\ncontent here\n", "\n", sep)
		if e := os.WriteFile(f, []byte(raw), 0600); e != nil {
			t.Fatal(e)
		}
		var prev string
		for i := 0; i < 2; i++ {
			v, e := WithOptions(root, f, Options{Project: "atlas", AutoPromote: true})
			if e != nil {
				t.Fatal(e)
			}
			if v.Path == prev {
				t.Fatal("overwritten")
			}
			prev = v.Path
			data, e := os.ReadFile(v.Path)
			if e != nil {
				t.Fatal(e)
			}
			for _, s := range []string{"source: manual", "captured_at:", `project: "atlas"`, "topic: build", `status: "fresh"`} {
				if strings.Count(string(data), s) != 1 {
					t.Fatal(s, string(data))
				}
			}
		}
	}
}
