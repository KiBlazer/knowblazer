package consolidate

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/knowblazer/knowblazer/internal/govern"
	"github.com/knowblazer/knowblazer/internal/textutil"
)

const (
	// clusterThreshold is the token overlap above which two fresh signals are
	// considered to be about the same topic and merged into one synthesized doc.
	clusterThreshold = 0.40
	// dedupeThreshold is the overlap above which a signal is treated as a
	// near-duplicate and folded into an earlier signal instead of repeated.
	dedupeThreshold = 0.85
	// topicThreshold is the overlap between a new signal and an existing
	// same-day document section that makes the signal append to that document.
	topicThreshold = 0.40
)

type Result struct {
	// Path is the first synthesized file written (kept for callers that expect
	// a single output); Paths holds every file written in this run.
	Path  string
	Paths []string
	Count int
}

type memory struct {
	project string
	path    string
	relPath string
	title   string
	body    string
	tokens  map[string]struct{}
}

func Run(repoRoot string) (Result, error) {
	fresh, err := freshMemories(repoRoot, true)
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
	seen := make(map[string]bool)
	for _, cluster := range clusterMemories(fresh) {
		target, appendable := appendTarget(targetDir, cluster, now)
		if appendable {
			if err := appendSignals(target, cluster, now); err != nil {
				return Result{}, err
			}
		} else {
			target = nextTargetPath(targetDir, now, clusterTitle(cluster))
			if err := os.WriteFile(target, synthesizedContent(cluster, now), 0o644); err != nil {
				return Result{}, err
			}
		}
		if !seen[target] {
			seen[target] = true
			paths = append(paths, target)
		}
	}
	for _, item := range fresh {
		if err := markConsolidated(item.path); err != nil {
			return Result{}, err
		}
	}
	return Result{Path: paths[0], Paths: paths, Count: len(fresh)}, nil
}

func CountFresh(repoRoot string) (int, error) {
	fresh, err := freshMemories(repoRoot, false)
	if err != nil {
		return 0, err
	}
	return len(fresh), nil
}

func CountSynthesized(repoRoot string) (int, error) {
	count := 0
	root := filepath.Join(repoRoot, "experience", "synthesized")
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err == nil && entry.IsDir() && strings.EqualFold(entry.Name(), "quarantine") {
			return filepath.SkipDir
		}
		if err != nil || !entry.Type().IsRegular() || filepath.Ext(path) != ".md" || strings.EqualFold(entry.Name(), "README.md") {
			return nil
		}
		count++
		return nil
	})
	return count, err
}

func freshMemories(repoRoot string, onlyMergeable bool) ([]memory, error) {
	root := filepath.Join(repoRoot, "experience", "auto")
	var items []memory
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err == nil && entry.IsDir() && strings.EqualFold(entry.Name(), "quarantine") {
			return filepath.SkipDir
		}
		if err != nil || !entry.Type().IsRegular() || filepath.Ext(path) != ".md" || strings.EqualFold(entry.Name(), "README.md") {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		text := string(content)
		project, mergeable := govern.ClusterProject(text)
		if (onlyMergeable && !mergeable) || !isFresh(text) {
			return nil
		}
		rel, err := filepath.Rel(repoRoot, path)
		if err != nil {
			return err
		}
		body := boundedBody(stripFrontMatter(text))
		items = append(items, memory{project: project,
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
	return govern.Fresh(content)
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
			if assigned[j] || items[j].project != items[i].project {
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

// appendTarget finds a synthesized document from the same day that already
// covers the cluster's topic, so a new signal extends it instead of creating
// another near-identical file.
func appendTarget(targetDir string, cluster []memory, now time.Time) (string, bool) {
	entries, err := os.ReadDir(targetDir)
	if err != nil {
		return "", false
	}
	clusterTokens := make(map[string]struct{})
	for _, item := range cluster {
		for term := range item.tokens {
			clusterTokens[term] = struct{}{}
		}
	}
	bestPath := ""
	bestScore := 0.0
	for _, entry := range entries {
		if !entry.Type().IsRegular() || filepath.Ext(entry.Name()) != ".md" || strings.EqualFold(entry.Name(), "README.md") {
			continue
		}
		path := filepath.Join(targetDir, entry.Name())
		content, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		text := string(content)
		project, mergeable := govern.ClusterProject(text)
		if !mergeable || project != cluster[0].project || !strings.Contains(text, `status: "synthesized"`) || !sameDay(text, entry.Name(), now) {
			continue
		}
		for _, body := range sectionBodies(text) {
			score := textutil.Jaccard(clusterTokens, textutil.TokenSet(stripSourceLines(body)))
			if score >= topicThreshold && score > bestScore {
				bestPath, bestScore = path, score
			}
		}
	}
	return bestPath, bestPath != ""
}

func sameDay(text string, name string, now time.Time) bool {
	day := now.Format("2006-01-02")
	if strings.HasPrefix(name, day) {
		return true
	}
	return strings.Contains(text, `captured_at: "`+day)
}

// appendSignals adds the cluster's signals to an existing synthesized document,
// keeping every source path and skipping bodies that are already present.
func appendSignals(path string, cluster []memory, now time.Time) error {
	content, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	text := string(content)
	front, body := splitDocument(text)

	present := make(map[string]bool)
	for _, existing := range sectionBodies(text) {
		present[normalizeBody(existing)] = true
	}

	var additions bytes.Buffer
	for _, item := range cluster {
		bodyText := item.body
		if bodyText == "" {
			bodyText = item.title
		}
		if present[normalizeBody(bodyText)] {
			continue
		}
		heading := item.title
		if textutil.IsGenericTitle(heading) {
			if summary := textutil.Summarize(bodyText, 60); summary != "" {
				heading = summary
			}
		}
		fmt.Fprintf(&additions, "### %s\n\nSource: `%s`\n\n%s\n\n", heading, item.relPath, bodyText)
	}
	if additions.Len() == 0 {
		return nil
	}

	merged := strings.TrimRight(body, "\n") + "\n\n" + additions.String()
	front = upsertList(front, "sources", collectSources(merged))
	front = upsertScalar(front, "updated_at", now.Format(time.RFC3339))
	return os.WriteFile(path, []byte("---\n"+strings.TrimRight(front, "\n")+"\n---\n"+merged), 0o644)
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
	var sources []string
	for _, item := range items {
		sources = append(sources, item.relPath)
	}
	var out bytes.Buffer
	out.WriteString("---\n")
	if items[0].project != "" {
		fmt.Fprintf(&out, "project: %s\n", strconv.Quote(items[0].project))
	}
	fmt.Fprintf(&out, `title: "%s"
type: "experience"
status: "synthesized"
source: "knowblazer consolidate"
sources:
%s
captured_at: "%s"
---

`, escapeYAML(title), yamlList(sources), capturedAt.Format(time.RFC3339))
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
	if !govern.Fresh(text) {
		return fmt.Errorf("fresh status changed before consolidation")
	}
	if strings.HasPrefix(text, "status:") {
		end := strings.IndexAny(text, "\r\n")
		if end < 0 {
			end = len(text)
		}
		return os.WriteFile(path, []byte(`status: "consolidated"`+text[end:]), 0644)
	}
	sep := "\n"
	if strings.HasPrefix(text, "---\r\n") {
		sep = "\r\n"
	}
	end := strings.Index(text, sep+"---")
	if end < 0 {
		return fmt.Errorf("missing front matter boundary")
	}
	lines := strings.Split(text[:end], sep)
	for i, line := range lines {
		key, _, ok := strings.Cut(line, ":")
		if ok && !strings.HasPrefix(key, " ") && !strings.HasPrefix(key, "\t") && strings.EqualFold(strings.TrimSpace(key), "status") {
			lines[i] = `status: "consolidated"`
			return os.WriteFile(path, []byte(strings.Join(lines, sep)+text[end:]), 0644)
		}
	}
	return fmt.Errorf("missing fresh status")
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

func splitDocument(text string) (front string, body string) {
	if !strings.HasPrefix(text, "---\n") {
		return "", text
	}
	end := strings.Index(text[4:], "\n---")
	if end < 0 {
		return "", text
	}
	return text[4 : 4+end], text[4+end+5:]
}

// sectionBodies returns the body of every "### " section in a document.
func sectionBodies(text string) []string {
	_, body := splitDocument(text)
	var out []string
	var current []string
	inSection := false
	flush := func() {
		if !inSection {
			return
		}
		if joined := strings.TrimSpace(strings.Join(current, "\n")); joined != "" {
			out = append(out, joined)
		}
	}
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "### ") {
			flush()
			current = nil
			inSection = true
			continue
		}
		if inSection {
			current = append(current, line)
		}
	}
	flush()
	return out
}

// stripSourceLines removes provenance lines so topic similarity is measured on
// the signal text instead of file paths.
func stripSourceLines(text string) string {
	var kept []string
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "Source:") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

func normalizeBody(text string) string {
	return strings.Join(strings.Fields(strings.ToLower(text)), " ")
}

var sourcePattern = regexp.MustCompile("Source: `([^`]+)`")

func collectSources(text string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, match := range sourcePattern.FindAllStringSubmatch(text, -1) {
		if seen[match[1]] {
			continue
		}
		seen[match[1]] = true
		out = append(out, match[1])
	}
	return out
}

func yamlList(values []string) string {
	var buf strings.Builder
	for _, value := range values {
		fmt.Fprintf(&buf, "  - \"%s\"", escapeYAML(value))
		buf.WriteString("\n")
	}
	return strings.TrimRight(buf.String(), "\n")
}

func upsertScalar(front string, key string, value string) string {
	line := fmt.Sprintf("%s: \"%s\"", key, escapeYAML(value))
	pattern := regexp.MustCompile("(?m)^" + regexp.QuoteMeta(key) + ":.*$")
	if pattern.MatchString(front) {
		return pattern.ReplaceAllString(front, line)
	}
	return strings.TrimRight(front, "\n") + "\n" + line
}

// upsertList replaces (or appends) a YAML list field in the front matter.
func upsertList(front string, key string, values []string) string {
	lines := strings.Split(front, "\n")
	out := make([]string, 0, len(lines)+len(values)+1)
	found := false
	inList := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, key+":") {
			found = true
			inList = true
			out = append(out, key+":")
			for _, value := range values {
				out = append(out, fmt.Sprintf("  - \"%s\"", escapeYAML(value)))
			}
			continue
		}
		if inList {
			if strings.HasPrefix(trimmed, "- ") {
				continue
			}
			inList = false
		}
		out = append(out, line)
	}
	if !found {
		out = append(out, key+":")
		for _, value := range values {
			out = append(out, fmt.Sprintf("  - \"%s\"", escapeYAML(value)))
		}
	}
	return strings.Join(out, "\n")
}
