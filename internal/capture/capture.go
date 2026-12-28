package capture

import (
	"errors"
	"fmt"
	"github.com/knowblazer/knowblazer/internal/govern"
	"os"
	"path/filepath"
	"strconv"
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
	Project     string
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
	wrapped := addFrontMatter(content, title, noteType, status, origin, now, scanResult.Level, opts.Project)
	for n := 2; ; n++ {
		f, err := os.OpenFile(targetPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if os.IsExist(err) {
			targetPath = filepath.Join(targetDir, fmt.Sprintf("%s-%s-%d.md", now.Format("2006-01-02-150405"), slug, n))
			continue
		}
		if err != nil {
			return Result{}, err
		}
		_, err = f.Write(wrapped)
		closeErr := f.Close()
		if err != nil || closeErr != nil {
			os.Remove(targetPath)
			return Result{}, errors.Join(err, closeErr)
		}
		break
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

func addFrontMatter(content []byte, title string, noteType string, status string, sourcePath string, capturedAt time.Time, scanLevel scan.Level, project string) []byte {
	body := string(content)
	sep := "\n"
	if strings.HasPrefix(body, "---\r\n") {
		sep = "\r\n"
	}
	existing := strings.HasPrefix(body, "---"+sep)
	fields := govern.Metadata(body)
	if existing && !strings.Contains(body[3:], sep+"---") {
		return content
	}
	var prefix strings.Builder
	prefix.WriteString("---" + sep)
	add := func(key, value string) {
		if _, ok := fields[key]; !ok && value != "" {
			prefix.WriteString(key + ": " + strconv.Quote(value) + sep)
		}
	}
	if !existing {
		add("title", title)
		add("type", noteType)
	}
	add("status", status)
	if _, ok := fields["sources"]; !ok {
		add("source", sourcePath)
	}
	add("captured_at", capturedAt.Format(time.RFC3339))
	add("scan_level", scanLevel.String())
	_, single := fields["scope"]
	_, multi := fields["scopes"]
	if !single && !multi {
		add("project", project)
	}
	if existing {
		return []byte(prefix.String() + body[3+len(sep):])
	}
	return []byte(prefix.String() + "---" + sep + sep + body)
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
