package capture

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/knowblazer/knowblazer/internal/scan"
	"github.com/knowblazer/knowblazer/internal/textutil"
)

type Result struct {
	Path      string
	ScanLevel scan.Level
	// Issues holds privacy-safe advisory quality findings. Capture still writes
	// the note unless StrictQuality is enabled.
	Issues []Issue `json:"issues,omitempty"`
}

// Options controls where a captured note lands and how it is described.
type Options struct {
	AutoPromote bool
	// Origin is the provenance label stored in front matter. It defaults to
	// sourcePath; callers that stage content in a temp file should pass a
	// stable label (e.g. "mcp:remember") so the memory stays traceable.
	Origin string
	// StrictQuality rejects captures with quality issues before any target
	// directory or file is created. The
	// KNOWBLAZER_CAPTURE_STRICT=1 environment variable enables it for CLI/MCP.
	StrictQuality bool
}

func Markdown(repoRoot string, sourcePath string) (Result, error) {
	return WithOptions(repoRoot, sourcePath, Options{})
}

func MarkdownAuto(repoRoot string, sourcePath string) (Result, error) {
	return WithOptions(repoRoot, sourcePath, Options{AutoPromote: true})
}

func WithOptions(repoRoot string, sourcePath string, opts Options) (Result, error) {
	return markdown(repoRoot, sourcePath, opts)
}

func markdown(repoRoot string, sourcePath string, opts Options) (Result, error) {
	autoPromote := opts.AutoPromote
	if !isMarkdown(sourcePath) {
		return Result{}, errors.New("only Markdown files are supported in MVP")
	}

	content, err := os.ReadFile(sourcePath)
	if err != nil {
		return Result{}, err
	}

	scanResult, err := scan.Path(sourcePath)
	if err != nil {
		return Result{}, err
	}

	now := time.Now()
	layer := "inbox"
	status := "candidate"
	noteType := layer
	targetDir := filepath.Join(repoRoot, layer, now.Format("2006-01-02"))
	if scanResult.Level == scan.High {
		layer = "quarantine"
		status = "quarantined"
		noteType = layer
		targetDir = filepath.Join(repoRoot, layer, now.Format("2006-01-02"))
	} else if autoPromote {
		layer = filepath.Join("experience", "auto")
		status = "fresh"
		noteType = "experience"
		targetDir = filepath.Join(repoRoot, "experience", "auto")
	}

	title := titleFromMarkdown(content, sourcePath)
	if textutil.IsGenericTitle(title) {
		if derived := textutil.Summarize(string(content), 60); derived != "" {
			title = derived
			content = retitleHeading(content, title)
		}
	}
	slug := textutil.Slug(title)
	if slug == "" {
		slug = "note"
	}
	origin := opts.Origin
	if origin == "" {
		origin = sourcePath
	}

	var issues []Issue
	if scanResult.Level != scan.High {
		issues = qualityIssues(repoRoot, content)
	}
	if strictQualityEnabled(opts) && len(issues) > 0 {
		return Result{ScanLevel: scanResult.Level, Issues: issues}, &QualityError{Issues: issues}
	}

	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return Result{}, err
	}

	targetPath := filepath.Join(targetDir, fmt.Sprintf("%s-%s.md", now.Format("2006-01-02-150405"), slug))
	wrapped := addFrontMatter(content, title, noteType, status, origin, now, scanResult.Level)
	if err := os.WriteFile(targetPath, wrapped, 0o644); err != nil {
		return Result{}, err
	}

	return Result{Path: targetPath, ScanLevel: scanResult.Level, Issues: issues}, nil
}

func isMarkdown(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	return ext == ".md" || ext == ".markdown"
}

func titleFromMarkdown(content []byte, sourcePath string) string {
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "# "))
		}
	}
	base := filepath.Base(sourcePath)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

func addFrontMatter(content []byte, title string, noteType string, status string, sourcePath string, capturedAt time.Time, scanLevel scan.Level) []byte {
	body := string(content)
	if strings.HasPrefix(body, "---\n") {
		return content
	}
	frontMatter := fmt.Sprintf(`---
title: "%s"
type: "%s"
status: "%s"
source: "%s"
captured_at: "%s"
scan_level: "%s"
---

`, escapeYAML(title), noteType, status, escapeYAML(sourcePath), capturedAt.Format(time.RFC3339), scanLevel.String())
	return []byte(frontMatter + body)
}

// retitleHeading replaces a generic H1 (e.g. "# Memory") with the derived
// title so document headings and front matter agree.
func retitleHeading(content []byte, title string) []byte {
	if title == "" || strings.HasPrefix(string(content), "---\n") {
		return content
	}
	lines := strings.Split(string(content), "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "# ") && textutil.IsGenericTitle(strings.TrimPrefix(trimmed, "# ")) {
			lines[i] = "# " + title
		}
		break
	}
	return []byte(strings.Join(lines, "\n"))
}

func escapeYAML(value string) string {
	return strings.ReplaceAll(value, `"`, `\"`)
}
