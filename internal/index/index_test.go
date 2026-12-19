package index

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/knowblazer/knowblazer/internal/repo"
)

func TestBuildAndSearchReviewedMemory(t *testing.T) {
	root := filepath.Join(t.TempDir(), "memory")
	if err := repo.Init(root); err != nil {
		t.Fatalf("repo.Init() error = %v", err)
	}
	deployDir := filepath.Join(root, "experience", "deployment")
	if err := os.MkdirAll(deployDir, 0o755); err != nil {
		t.Fatalf("mkdir experience: %v", err)
	}
	if err := os.WriteFile(filepath.Join(deployDir, "deploy.md"), []byte("# Deploy\n\nRun smoke tests after deploy.\n"), 0o644); err != nil {
		t.Fatalf("write experience: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "quarantine", "secret.md"), []byte("# Secret\n\ndeploy password\n"), 0o644); err != nil {
		t.Fatalf("write quarantine: %v", err)
	}

	idx, err := Build(root)
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if len(idx.Documents) == 0 {
		t.Fatal("Build() produced no documents")
	}
	hits, err := Search(root, "deploy smoke")
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(hits) == 0 || hits[0].Path != "experience/deployment/deploy.md" {
		t.Fatalf("hits = %#v", hits)
	}
	for _, hit := range hits {
		if hit.Path == "quarantine/secret.md" {
			t.Fatalf("search included quarantine: %#v", hits)
		}
	}
}

func TestBuildAndSearchChineseQuery(t *testing.T) {
	root := filepath.Join(t.TempDir(), "memory")
	if err := repo.Init(root); err != nil {
		t.Fatalf("repo.Init() error = %v", err)
	}
	expDir := filepath.Join(root, "experience", "deployment")
	if err := os.MkdirAll(expDir, 0o755); err != nil {
		t.Fatalf("mkdir experience: %v", err)
	}
	if err := os.WriteFile(filepath.Join(expDir, "plane.md"), []byte("# Plane 部署经验\n\nPlane 平台使用 Docker Compose 部署。\n"), 0o644); err != nil {
		t.Fatalf("write plane.md: %v", err)
	}

	hits, err := Search(root, "Plane部署")
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(hits) == 0 {
		t.Fatalf("Search('Plane部署') returned 0 hits")
	}
	if hits[0].Path != "experience/deployment/plane.md" {
		t.Fatalf("hits[0].Path = %q, want experience/deployment/plane.md", hits[0].Path)
	}
}

func TestSearchPrioritizesShortFocusedNoteOverLongDilutedNote(t *testing.T) {
	root := filepath.Join(t.TempDir(), "memory")
	if err := repo.Init(root); err != nil {
		t.Fatalf("repo.Init() error = %v", err)
	}
	expDir := filepath.Join(root, "experience", "networking")
	if err := os.MkdirAll(expDir, 0o755); err != nil {
		t.Fatalf("mkdir experience: %v", err)
	}

	focused := "# gRPC Timeout\n\nFix grpc deadline exceeded by increasing client timeout to 10s.\n"
	if err := os.WriteFile(filepath.Join(expDir, "z_focused.md"), []byte(focused), 0o644); err != nil {
		t.Fatalf("write z_focused.md: %v", err)
	}

	diluted := "# Network Overview Log\n\n"
	for i := 0; i < 500; i++ {
		diluted += "unrelated gateway routing traffic information packet header\n"
	}
	for i := 0; i < 6; i++ {
		diluted += "casually mentioned fix grpc deadline exceeded and timeout in background worker\n"
		for j := 0; j < 50; j++ {
			diluted += "irrelevant log lines metrics counters\n"
		}
	}
	if err := os.WriteFile(filepath.Join(expDir, "a_diluted.md"), []byte(diluted), 0o644); err != nil {
		t.Fatalf("write a_diluted.md: %v", err)
	}

	hits, err := Search(root, "fix grpc deadline exceeded timeout")
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(hits) < 2 {
		t.Fatalf("expected at least 2 hits, got %d", len(hits))
	}
	if hits[0].Path != "experience/networking/z_focused.md" {
		t.Fatalf("expected top hit to be z_focused.md, got %s (score %v vs %v)", hits[0].Path, hits[0].Score, hits[1].Score)
	}

}

func TestSearchRebuildsStaleIndex(t *testing.T) {
	root := filepath.Join(t.TempDir(), "memory")
	if err := repo.Init(root); err != nil {
		t.Fatalf("repo.Init() error = %v", err)
	}
	dir := filepath.Join(root, "experience", "ops")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir experience: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "alpha.md"), []byte("# Alpha\n\nAlpha runbook lives here.\n"), 0o644); err != nil {
		t.Fatalf("write alpha: %v", err)
	}
	if _, err := Build(root); err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	// Make the index look older than the corpus, then add a new document.
	indexPath := filepath.Join(root, ".knowblazer", "index.json")
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(indexPath, old, old); err != nil {
		t.Fatalf("chtimes index: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "beta.md"), []byte("# Beta\n\nBeta failover needs a manual drain.\n"), 0o644); err != nil {
		t.Fatalf("write beta: %v", err)
	}

	hits, err := Search(root, "beta failover")
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(hits) == 0 || hits[0].Path != "experience/ops/beta.md" {
		t.Fatalf("stale index not rebuilt, hits = %#v", hits)
	}
}

func TestBuildSkipsConsolidatedAutoMemories(t *testing.T) {
	root := filepath.Join(t.TempDir(), "memory")
	if err := repo.Init(root); err != nil {
		t.Fatalf("repo.Init() error = %v", err)
	}
	autoDir := filepath.Join(root, "experience", "auto")
	if err := os.MkdirAll(autoDir, 0o755); err != nil {
		t.Fatalf("mkdir auto: %v", err)
	}
	archived := `---
title: "Memory"
status: "consolidated"
---

# Memory

Archived duplicate of a synthesized memory.
`
	if err := os.WriteFile(filepath.Join(autoDir, "old.md"), []byte(archived), 0o644); err != nil {
		t.Fatalf("write archived: %v", err)
	}
	synthDir := filepath.Join(root, "experience", "synthesized")
	if err := os.MkdirAll(synthDir, 0o755); err != nil {
		t.Fatalf("mkdir synthesized: %v", err)
	}
	if err := os.WriteFile(filepath.Join(synthDir, "new.md"), []byte("# Archived duplicate\n\nArchived duplicate of a synthesized memory.\n"), 0o644); err != nil {
		t.Fatalf("write synthesized: %v", err)
	}

	hits, err := Search(root, "archived duplicate synthesized")
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(hits) == 0 {
		t.Fatal("Search() returned no hits")
	}
	for _, hit := range hits {
		if strings.HasPrefix(hit.Path, "experience/auto/") {
			t.Fatalf("index included archived auto memory: %#v", hits)
		}
	}
}

func TestSearchRebuildsOutdatedIndexVersion(t *testing.T) {
	root := filepath.Join(t.TempDir(), "memory")
	if err := repo.Init(root); err != nil {
		t.Fatalf("repo.Init() error = %v", err)
	}
	dir := filepath.Join(root, "experience", "ops")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir experience: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "gamma.md"), []byte("# Gamma\n\nGamma drill needs a standby leader.\n"), 0o644); err != nil {
		t.Fatalf("write gamma: %v", err)
	}
	// Simulate an index written by an older rule set.
	legacy := `{"version": 1, "documents": []}`
	if err := os.WriteFile(filepath.Join(root, ".knowblazer", "index.json"), []byte(legacy), 0o644); err != nil {
		t.Fatalf("write legacy index: %v", err)
	}
	hits, err := Search(root, "standby leader")
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(hits) == 0 || hits[0].Path != "experience/ops/gamma.md" {
		t.Fatalf("outdated index not rebuilt, hits = %#v", hits)
	}
}
