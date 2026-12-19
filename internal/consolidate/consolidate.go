package consolidate

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/knowblazer/knowblazer/internal/textutil"
)

const (
	// clusterThreshold is the token overlap above which two fresh signals are
	// considered to be about the same topic and merged into one synthesized doc.
	clusterThreshold = 0.40
	// dedupeThreshold is the overlap above which a signal is treated as a
	// near-duplicate and folded into an earlier signal instead of repeated.
	dedupeThreshold = 0.85
)

type Result struct {
	// Path is the first synthesized file written (kept for callers that expect
	// a single output); Paths holds every file written in this run.
	Path  string
	Paths []string
	Count int
}

type memory struct {
	path    string
	relPath string
	title   string
	body    string
	tokens  map[string]struct{}
}

func Run(repoRoot string) (Result, error) {
	fresh, err := freshMemories(repoRoot)
	if err != nil {
		return Result{}, err
	}
	if len(fresh) == 0 {
		return Result{}, nil
	}

	now := time.Now()
	targetDir := filepath.Join(repoRoot, "experience", "synthesized")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return Result{}, err
	}

	var paths []string
	for _, cluster := range clusterMemories(fresh) {
		target := nextTargetPath(targetDir, now, clusterTitle(cluster))
		if err := os.WriteFile(target, synthesizedContent(cluster, now), 0o644); err != nil {
			return Result{}, err
		}
		paths = append(paths, target)
	}
	for _, item := range fresh {
		if err := markConsolidated(item.path); err != nil {
			return Result{}, err
		}
	}
	return Result{Path: paths[0], Paths: paths, Count: len(fresh)}, nil
}

func CountFresh(repoRoot string) (int, error) {
	fresh, err := freshMemories(repoRoot)
	if err != nil {
		return 0, err
	}
	return len(fresh), nil
}

func CountSynthesized(repoRoot string) (int, error) {
	count := 0
	root := filepath.Join(repoRoot, "experience", "synthesized")
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(path) != ".md" || strings.EqualFold(entry.Name(), "README.md") {
			return nil
		}
		count++
		return nil
	})
	return count, err
}

func freshMemories(repoRoot string) ([]memory, error) {
	root := filepath.Join(repoRoot, "experience", "auto")
	var items []memory
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(path) != ".md" || strings.EqualFold(entry.Name(), "README.md") {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := string(content)
		if !isFresh(text) {
			return nil
		}
		rel, err := filepath.Rel(repoRoot, path)
		if err != nil {
			return err
		}
		body := boundedBody(stripFrontMatter(text))
		items = append(items, memory{
			path:    path,
			relPath: filepath.ToSlash(rel),
			title:   title(text),
			body:    body,
			tokens:  textutil.TokenSet(body),
		})
		return nil
	})
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	sort.Slice(items, func(i, j int) bool { return items[i].relPath < items[j].relPath })
	return items, nil
}

func isFresh(content string) bool {
	return strings.Contains(content, `status: "fresh"`) || strings.Contains(content, `status: "auto_promoted"`)
}

// clusterMemories groups signals whose token overlap crosses clusterThreshold.
// Near-duplicates (dedupeThreshold) are dropped from the group but still get
// marked consolidated, so repeated signals are not written twice.
func clusterMemories(items []memory) [][]memory {
	assigned := make([]bool, len(items))
	var clusters [][]memory
	for i := range items {
		if assigned[i] {
			continue
		}
		assigned[i] = true
		cluster := []memory{items[i]}
		for j := i + 1; j < len(items); j++ {
			if assigned[j] {
				continue
			}
			if textutil.Jaccard(items[i].tokens, items[j].tokens) < clusterThreshold {
				continue
			}
			assigned[j] = true
			if isNearDuplicate(cluster, items[j]) {
				continue
			}
			cluster = append(cluster, items[j])
		}
		clusters = append(clusters, cluster)
	}
	return clusters
}

func isNearDuplicate(cluster []memory, candidate memory) bool {
	for _, member := range cluster {
		if textutil.Jaccard(member.tokens, candidate.tokens) >= dedupeThreshold {
			return true
		}
	}
	return false
}

func clusterTitle(items []memory) string {
	longest := ""
	for _, item := range items {
		if len(item.body) > len(longest) {
			longest = item.body
		}
	}
	if summary := textutil.Summarize(longest, 60); summary != "" {
		return summary
	}
	for _, item := range items {
		if !textutil.IsGenericTitle(item.title) {
			return item.title
		}
	}
	return "Memory"
}

func nextTargetPath(targetDir string, now time.Time, title string) string {
	slug := textutil.Slug(title)
	if slug == "" {
		slug = "synthesized-memory"
	}
	base := now.Format("2006-01-02-150405")
	target := filepath.Join(targetDir, base+"-"+slug+".md")
	for n := 2; fileExists(target); n++ {
		target = filepath.Join(targetDir, fmt.Sprintf("%s-%d-%s.md", base, n, slug))
	}
	return target
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func synthesizedContent(items []memory, capturedAt time.Time) []byte {
	title := clusterTitle(items)
	var out bytes.Buffer
	fmt.Fprintf(&out, `---
title: "%s"
type: "experience"
status: "synthesized"
source: "knowblazer consolidate"
captured_at: "%s"
---

`, escapeYAML(title), capturedAt.Format(time.RFC3339))
	fmt.Fprintf(&out, "# %s\n\n", title)
	fmt.Fprintln(&out, "Automatically consolidated from fresh memory signals.")
	fmt.Fprintln(&out)
	fmt.Fprintln(&out, "## Source Signals")
	fmt.Fprintln(&out)
	for _, item := range items {
		body := item.body
		if body == "" {
			body = item.title
		}
		heading := item.title
		if textutil.IsGenericTitle(heading) {
			if summary := textutil.Summarize(body, 60); summary != "" {
				heading = summary
			}
		}
		fmt.Fprintf(&out, "### %s\n\n", heading)
		fmt.Fprintf(&out, "Source: `%s`\n\n", item.relPath)
		fmt.Fprintln(&out, body)
		fmt.Fprintln(&out)
	}
	return out.Bytes()
}

func escapeYAML(value string) string {
	return strings.ReplaceAll(value, `"`, `\"`)
}

func markConsolidated(path string) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := string(content)
	replacements := []string{`status: "fresh"`, `status: "auto_promoted"`}
	for _, old := range replacements {
		if strings.Contains(text, old) {
			text = strings.Replace(text, old, `status: "consolidated"`, 1)
			return os.WriteFile(path, []byte(text), 0o644)
		}
	}
	return nil
}

func title(content string) string {
	body := stripFrontMatter(content)
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "title:") {
			candidate := strings.Trim(strings.TrimSpace(strings.TrimPrefix(line, "title:")), `"`)
			if !textutil.IsGenericTitle(candidate) {
				return candidate
			}
			break
		}
	}
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "# ") {
			candidate := strings.TrimSpace(strings.TrimPrefix(line, "# "))
			if !textutil.IsGenericTitle(candidate) {
				return candidate
			}
			break
		}
	}
	if summary := textutil.Summarize(body, 60); summary != "" {
		return summary
	}
	return "Memory"
}

func stripFrontMatter(content string) string {
	if !strings.HasPrefix(content, "---\n") {
		return content
	}
	end := strings.Index(content[4:], "\n---")
	if end < 0 {
		return content
	}
	return content[end+8:]
}

func boundedBody(content string) string {
	const maxLines = 25
	const maxChars = 1500

	var lines []string
	started := false
	truncated := false
	rawLines := strings.Split(content, "\n")
	for i, raw := range rawLines {
		trimmed := strings.TrimSpace(raw)
		if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "---") {
			continue
		}
		if trimmed == "" {
			if !started {
				continue
			}
			if len(lines) > 0 && lines[len(lines)-1] == "" {
				continue
			}
			lines = append(lines, "")
			continue
		}
		started = true
		lines = append(lines, raw)
		if len(lines) >= maxLines {
			if i+1 < len(rawLines) {
				truncated = true
			}
			break
		}
	}
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	body := strings.Join(lines, "\n")
	if utf8.RuneCountInString(body) > maxChars {
		runes := []rune(body)
		return string(runes[:maxChars]) + "\n[truncated]"
	}
	if truncated {
		return body + "\n[truncated]"
	}
	return body
}
