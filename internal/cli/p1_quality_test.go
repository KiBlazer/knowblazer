package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/knowblazer/knowblazer/internal/capture"
)

func TestRememberQualityModes(t *testing.T) {
	root := t.TempDir()
	var warnings bytes.Buffer
	t.Setenv("KNOWBLAZER_CAPTURE_STRICT", "1")
	markdown, err := (capture.Record{}).Markdown("待验证 Deploy release with staged database migration checks")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rememberMarkdown(root, markdown, &warnings, ""); err == nil || !strings.Contains(err.Error(), "unverified") {
		t.Fatalf("unexpected strict result %v", err)
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatal("strict capture mutated repository")
	}
	t.Setenv("KNOWBLAZER_CAPTURE_STRICT", "")
	if _, err := rememberMarkdown(root, markdown, &warnings, ""); err != nil || !strings.Contains(warnings.String(), "unverified") {
		t.Fatalf("advisory %v %s", err, warnings.String())
	}
	t.Setenv("KNOWBLAZER_CAPTURE_STRICT", "1")
	if _, err := rememberMarkdown(root, markdown, &warnings, ""); err == nil || !strings.Contains(err.Error(), "exact_duplicate") || strings.Contains(err.Error(), filepath.Base(root)) || strings.Contains(err.Error(), "Deploy") {
		t.Fatalf("duplicate %v", err)
	}
}
