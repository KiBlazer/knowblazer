// Package govern inspects existing experience memory without modifying it.
//
// It provides a read-only lifecycle view (including provenance and explicit
// supersedes links) and a cross-day review plan for possible duplicates.
// It never writes, rewrites, merges, or deletes memory files.
package govern

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/knowblazer/knowblazer/internal/textutil"
)

type Options struct {
	Topic         string
	Scope         string
	VerifySources bool
}

type Report struct {
	ReadOnly   bool             `json:"read_only"`
	AutoMerge  bool             `json:"auto_merge"`
	Topic      string           `json:"topic,omitempty"`
	Scope      string           `json:"scope,omitempty"`
	Summary    Summary          `json:"summary"`
	Lifecycle  []File           `json:"lifecycle"`
	Sources    SourceReport     `json:"sources"`
	Supersedes SupersedesReport `json:"supersedes"`
	ReviewPlan Plan             `json:"review_plan"`
	Issues     []Issue          `json:"issues"`
}

type Summary struct {
	Total             int `json:"total"`
	Active            int `json:"active"`
	Fresh             int `json:"fresh"`
	Synthesized       int `json:"synthesized"`
	Consolidated      int `json:"consolidated"`
	Superseded        int `json:"superseded"`
	Legacy            int `json:"legacy"`
	Other             int `json:"other"`
	VerifiedSources   int `json:"verified_sources"`
	MissingSources    int `json:"missing_sources"`
	InvalidSources    int `json:"invalid_sources"`
	InvalidReferences int `json:"invalid_references"`
	Conflicts         int `json:"conflicts"`
	DuplicateGroups   int `json:"duplicate_groups"`
	ReviewItems       int `json:"review_items"`
}

type File struct {
	Verification      string        `json:"verification,omitempty"`
	Path              string        `json:"path"`
	ID                string        `json:"id,omitempty"`
	Title             string        `json:"title,omitempty"`
	Status            string        `json:"status,omitempty"`
	Lifecycle         string        `json:"lifecycle"`
	State             string        `json:"state"`
	Legacy            bool          `json:"legacy"`
	Superseded        bool          `json:"superseded"`
	Topic             []string      `json:"topics,omitempty"`
	Scope             []string      `json:"scopes,omitempty"`
	Day               string        `json:"day,omitempty"`
	Sources           []string      `json:"sources,omitempty"`
	Provenance        []string      `json:"provenance,omitempty"`
	SourceChecks      []SourceCheck `json:"source_checks,omitempty"`
	VerifiedSources   []string      `json:"verified_sources,omitempty"`
	MissingSources    []string      `json:"missing_sources,omitempty"`
	InvalidSources    []string      `json:"invalid_sources,omitempty"`
	Supersedes        []string      `json:"supersedes,omitempty"`
	SupersededBy      []string      `json:"superseded_by,omitempty"`
	InvalidSupersedes []string      `json:"invalid_supersedes,omitempty"`
	InvalidRefs       []string      `json:"invalid_refs,omitempty"`
}

type SourceCheck struct {
	Path   string `json:"path"`
	Source string `json:"source"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

type SourceReport struct {
	Checked  int           `json:"checked"`
	Verified []SourceCheck `json:"verified"`
	Missing  []SourceCheck `json:"missing"`
	Invalid  []SourceCheck `json:"invalid"`
}

type SupersedesReport struct {
	Edges       []SupersedeEdge `json:"edges"`
	InvalidRefs []RefIssue      `json:"invalid_refs"`
	Conflicts   []Conflict      `json:"conflicts"`
}

type SupersedeEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Ref  string `json:"ref"`
}

type RefIssue struct {
	Path    string `json:"path"`
	Ref     string `json:"ref"`
	Message string `json:"message"`
}

type Conflict struct {
	Type    string   `json:"type"`
	Paths   []string `json:"paths,omitempty"`
	Ref     string   `json:"ref,omitempty"`
	Message string   `json:"message"`
}

type Plan struct {
	ReadOnly  bool             `json:"read_only"`
	AutoMerge bool             `json:"auto_merge"`
	Groups    []DuplicateGroup `json:"groups"`
	Items     []ReviewItem     `json:"items"`
}

type DuplicateGroup struct {
	ID         string        `json:"id"`
	Reason     string        `json:"reason"`
	CrossDay   bool          `json:"cross_day"`
	Days       []string      `json:"days"`
	Members    []GroupMember `json:"members"`
	Provenance []string      `json:"provenance"`
	Action     string        `json:"action"`
	AutoMerge  bool          `json:"auto_merge"`
}

type GroupMember struct {
	Path       string   `json:"path"`
	Day        string   `json:"day,omitempty"`
	ID         string   `json:"id,omitempty"`
	Lifecycle  string   `json:"lifecycle"`
	Status     string   `json:"status,omitempty"`
	Provenance []string `json:"provenance,omitempty"`
	Sources    []string `json:"sources,omitempty"`
}

type ReviewItem struct {
	Type    string   `json:"type"`
	Summary string   `json:"summary"`
	Paths   []string `json:"paths,omitempty"`
	Ref     string   `json:"ref,omitempty"`
	Action  string   `json:"action"`
}

type Issue struct {
	Type    string   `json:"type"`
	Path    string   `json:"path,omitempty"`
	Paths   []string `json:"paths,omitempty"`
	Ref     string   `json:"ref,omitempty"`
	Message string   `json:"message"`
}

type document struct {
	verification string
	path         string
	id           string
	title        string
	status       string
	text         string
	body         string
	hasFront     bool
	topics       []string
	scopes       []string
	day          string
	provenance   []string
	pathRefs     []string
	supersedes   []string
	sourceChecks []SourceCheck
	verified     []string
	missing      []string
	invalidSrc   []string
	invalidSuper []string
	supersededBy []string
	superseded   bool
	lifecycle    string
	legacy       bool
}

var (
	dateInName    = regexp.MustCompile(`(20\d{2}-\d{2}-\d{2})`)
	dateOnly      = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}`)
	bodySource    = regexp.MustCompile(`(?im)^\s*Source:\s*(` + "`" + `([^` + "`" + `]+)` + "`" + `|(.+?))\s*$`)
	supersedeLine = regexp.MustCompile(`(?im)^\s*Supersedes:\s*(` + "`" + `([^` + "`" + `]+)` + "`" + `|(.+?))\s*$`)
)

var knownLayers = []string{"experience/", "daily/", "projects/", "profile/", "inbox/", "quarantine/"}

func Inspect(repoRoot string, opts Options) (Report, error) {
	if strings.TrimSpace(repoRoot) == "" {
		return Report{}, fmt.Errorf("repo path is required")
	}
	absRoot, err := filepath.Abs(repoRoot)
	if err != nil {
		return Report{}, err
	}
	rootReal := absRoot
	if resolved, err := filepath.EvalSymlinks(absRoot); err == nil {
		rootReal = resolved
	}

	docs, err := loadDocuments(rootReal, opts.VerifySources)
	if err != nil {
		return Report{}, err
	}

	// Resolve supersedes against all discovered documents before applying
	// optional filters, so filtering never turns a valid reference invalid.
	supersedesReport, issues := resolveSupersedes(docs)

	filtered := make([]*document, 0, len(docs))
	for _, doc := range docs {
		if matchesFilters(doc, opts) {
			filtered = append(filtered, doc)
		}
	}
	sort.Slice(filtered, func(i, j int) bool { return filtered[i].path < filtered[j].path })

	report := Report{
		ReadOnly:  true,
		AutoMerge: false,
		Topic:     strings.TrimSpace(opts.Topic),
		Scope:     strings.TrimSpace(opts.Scope),
		Lifecycle: make([]File, 0, len(filtered)),
		Supersedes: SupersedesReport{
			Edges:       []SupersedeEdge{},
			InvalidRefs: []RefIssue{},
			Conflicts:   []Conflict{},
		},
		Sources: SourceReport{
			Verified: []SourceCheck{},
			Missing:  []SourceCheck{},
			Invalid:  []SourceCheck{},
		},
		ReviewPlan: Plan{
			ReadOnly:  true,
			AutoMerge: false,
			Groups:    []DuplicateGroup{},
			Items:     []ReviewItem{},
		},
		Issues: []Issue{},
	}

	included := make(map[string]bool, len(filtered))
	for _, d := range filtered {
		included[d.path] = true
		f := toFile(d)
		report.Lifecycle = append(report.Lifecycle, f)
		report.Summary.Total++
		if f.State == "active" {
			report.Summary.Active++
		}
		switch f.Lifecycle {
		case "fresh":
			report.Summary.Fresh++
		case "synthesized":
			report.Summary.Synthesized++
		case "consolidated":
			report.Summary.Consolidated++
		case "superseded":
			report.Summary.Superseded++
		case "legacy":
			report.Summary.Legacy++
		default:
			if f.Lifecycle != "active" {
				report.Summary.Other++
			}
		}
		for _, check := range d.sourceChecks {
			report.Sources.Checked++
			if check.Status != "verified" {
				issues = append(issues, Issue{Type: "source_" + check.Status, Path: d.path, Ref: check.Source, Message: check.Detail})
			}
			switch check.Status {
			case "verified":
				report.Sources.Verified = append(report.Sources.Verified, check)
				report.Summary.VerifiedSources++
			case "missing":
				report.Sources.Missing = append(report.Sources.Missing, check)
				report.Summary.MissingSources++
			case "invalid":
				report.Sources.Invalid = append(report.Sources.Invalid, check)
				report.Summary.InvalidSources++
			}
		}
	}
	for _, edge := range supersedesReport.Edges {
		if included[edge.From] || included[edge.To] {
			report.Supersedes.Edges = append(report.Supersedes.Edges, edge)
		}
	}
	for _, ref := range supersedesReport.InvalidRefs {
		if included[ref.Path] {
			report.Supersedes.InvalidRefs = append(report.Supersedes.InvalidRefs, ref)
		}
	}
	for _, conflict := range supersedesReport.Conflicts {
		if conflictRelevant(conflict, included) {
			report.Supersedes.Conflicts = append(report.Supersedes.Conflicts, conflict)
		}
	}
	for _, issue := range issues {
		if issue.Path == "" || included[issue.Path] || anyIncluded(issue.Paths, included) {
			report.Issues = append(report.Issues, issue)
		}
	}

	report.Summary.InvalidReferences = len(report.Supersedes.InvalidRefs)
	report.Summary.Conflicts = len(report.Supersedes.Conflicts)

	groups := buildDuplicateGroups(filtered)
	report.ReviewPlan.Groups = append(report.ReviewPlan.Groups, groups...)
	report.Summary.DuplicateGroups = len(groups)

	// The review plan is intentionally manual-only. Add duplicate groups first,
	// then lifecycle/source/supersedes issues for a complete review queue.
	for _, group := range groups {
		paths := make([]string, 0, len(group.Members))
		for _, m := range group.Members {
			paths = append(paths, m.Path)
		}
		summary := "review duplicate group"
		if group.CrossDay {
			summary = "review cross-day duplicate group"
		}
		report.ReviewPlan.Items = append(report.ReviewPlan.Items, ReviewItem{
			Type:    "duplicate_group",
			Summary: summary,
			Paths:   paths,
			Action:  "manual_review",
		})
	}
	for _, item := range report.Issues {
		paths := []string{}
		if item.Path != "" {
			paths = append(paths, item.Path)
		}
		paths = append(paths, item.Paths...)
		paths = uniqueSorted(paths)
		report.ReviewPlan.Items = append(report.ReviewPlan.Items, ReviewItem{
			Type:    item.Type,
			Summary: item.Message,
			Paths:   paths,
			Ref:     item.Ref,
			Action:  "manual_review",
		})
	}
	report.ReviewPlan.Items = dedupeReviewItems(report.ReviewPlan.Items)
	report.ReviewPlan.AutoMerge = false
	report.ReviewPlan.ReadOnly = true
	report.Summary.ReviewItems = len(report.ReviewPlan.Items)
	return report, nil
}

func dedupeReviewItems(items []ReviewItem) []ReviewItem {
	seen := map[string]bool{}
	out := make([]ReviewItem, 0, len(items))
	for _, item := range items {
		key := item.Type + "\x00" + item.Ref + "\x00" + item.Summary + "\x00" + strings.Join(item.Paths, ",")
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, item)
	}
	return out
}

func anyIncluded(paths []string, included map[string]bool) bool {
	for _, p := range paths {
		if included[p] {
			return true
		}
	}
	return false
}

func conflictRelevant(c Conflict, included map[string]bool) bool {
	if len(c.Paths) == 0 {
		return true
	}
	return anyIncluded(c.Paths, included)
}

func inactive(status string) bool {
	switch status {
	case "expired", "revoked", "withdrawn", "retired", "obsolete", "retracted":
		return true
	}
	return false
}

func toFile(d *document) File {
	f := File{Verification: d.verification,
		Path:              d.path,
		ID:                d.id,
		Title:             d.title,
		Status:            d.status,
		Lifecycle:         d.lifecycle,
		State:             "active",
		Legacy:            d.legacy,
		Superseded:        d.superseded,
		Topic:             append([]string(nil), d.topics...),
		Scope:             append([]string(nil), d.scopes...),
		Day:               d.day,
		Sources:           append([]string(nil), d.provenance...),
		Provenance:        append([]string(nil), d.provenance...),
		SourceChecks:      append([]SourceCheck(nil), d.sourceChecks...),
		VerifiedSources:   append([]string(nil), d.verified...),
		MissingSources:    append([]string(nil), d.missing...),
		InvalidSources:    append([]string(nil), d.invalidSrc...),
		Supersedes:        append([]string(nil), d.supersedes...),
		SupersededBy:      append([]string(nil), d.supersededBy...),
		InvalidSupersedes: append([]string(nil), d.invalidSuper...),
	}
	if inactive(f.Status) {
		f.State = "inactive"
	}
	if f.Superseded {
		f.State = "superseded"
	}
	invalid := append([]string(nil), d.invalidSrc...)
	invalid = append(invalid, d.invalidSuper...)
	f.InvalidRefs = uniqueSorted(invalid)
	return f
}

func loadDocuments(root string, verifySources bool) ([]*document, error) {
	experienceRoot := filepath.Join(root, "experience")
	var docs []*document
	err := filepath.WalkDir(experienceRoot, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			if os.IsNotExist(walkErr) && path == experienceRoot {
				return nil
			}
			return walkErr
		}
		if entry == nil {
			return nil
		}
		if entry.IsDir() {
			name := strings.ToLower(entry.Name())
			if entry.Name() != filepath.Base(experienceRoot) && (name == "quarantine" || name == ".git" || strings.HasPrefix(name, ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		// Never follow symlinks out of the repository and only inspect markdown.
		if !entry.Type().IsRegular() || filepath.Ext(path) != ".md" || strings.EqualFold(entry.Name(), "README.md") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		if !strings.HasPrefix(relSlash, "experience/") || strings.Contains(strings.ToLower(relSlash), "/quarantine/") {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		doc := parseDocument(relSlash, string(content))
		if verifySources {
			verifyDocumentSources(root, doc)
		}
		docs = append(docs, doc)
		return nil
	})
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	sort.Slice(docs, func(i, j int) bool { return docs[i].path < docs[j].path })
	return docs, nil
}

func parseDocument(relPath, content string) *document {
	text := strings.ReplaceAll(content, "\r\n", "\n")
	fields, body, hasFront := parseFrontMatter(text)
	doc := &document{
		path:     relPath,
		text:     text,
		body:     body,
		hasFront: hasFront,
	}
	doc.verification = firstValue(fields, "verification", "verified")
	doc.id = firstValue(fields, "id", "experience_id", "memory_id")
	doc.status = strings.ToLower(strings.TrimSpace(firstValue(fields, "status")))
	validity := strings.ToLower(firstValue(fields, "validity"))
	if inactive(validity) || validity == "superseded" {
		doc.status = validity
	}
	doc.title = firstValue(fields, "title")
	if doc.title == "" {
		doc.title = firstHeading(body)
	}
	if doc.title == "" {
		doc.title = strings.TrimSuffix(filepath.Base(relPath), filepath.Ext(relPath))
	}

	doc.topics = collectValues(fields, "topic", "topics", "tags")
	doc.scopes = collectValues(fields, "scope", "scopes", "project")

	// Provenance includes front matter source/sources plus body Source: lines.
	doc.provenance = append(doc.provenance, collectValues(fields, "source", "sources")...)
	for _, match := range bodySource.FindAllStringSubmatch(body, -1) {
		value := match[2]
		if value == "" {
			value = match[3]
		}
		value = strings.TrimSpace(value)
		if value != "" {
			doc.provenance = append(doc.provenance, value)
		}
	}
	doc.provenance = uniqueSorted(doc.provenance)

	for _, value := range doc.provenance {
		if isPathReference(value) {
			doc.pathRefs = append(doc.pathRefs, normalizeRef(value))
		}
	}
	doc.pathRefs = uniqueSorted(doc.pathRefs)

	doc.supersedes = collectValues(fields, "supersedes", "supersede")
	for _, match := range supersedeLine.FindAllStringSubmatch(body, -1) {
		value := match[2]
		if value == "" {
			value = match[3]
		}
		value = strings.TrimSpace(value)
		if value != "" {
			doc.supersedes = append(doc.supersedes, value)
		}
	}
	doc.supersedes = uniquePreserve(doc.supersedes)

	doc.day = extractDay(fields, relPath, doc.provenance)
	doc.legacy = !hasFront || doc.status == ""
	doc.lifecycle = initialLifecycle(doc.status, doc.legacy)
	return doc
}

func parseFrontMatter(text string) (map[string][]string, string, bool) {
	fields := map[string][]string{}
	if !strings.HasPrefix(text, "---\n") {
		return fields, text, false
	}
	rest := text[4:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return fields, text, false
	}
	front := rest[:end]
	body := rest[end+4:]
	if strings.HasPrefix(body, "\n") {
		body = body[1:]
	}
	current := ""
	for _, raw := range strings.Split(front, "\n") {
		line := strings.TrimRight(raw, " \t")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "-") && len(trimmed) == 1 {
			if current == "" {
				continue
			}
			value := strings.TrimSpace(strings.TrimPrefix(trimmed, "-"))
			value = parseScalar(value)
			if value != "" {
				fields[current] = append(fields[current], value)
			}
			continue
		}
		key, value, ok := strings.Cut(trimmed, ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			// Nested keys are not top-level lifecycle declarations.
			current = ""
			continue
		}
		current = key
		value = strings.TrimSpace(value)
		if value == "" {
			if _, exists := fields[key]; !exists {
				fields[key] = nil
			}
			continue
		}
		if strings.HasPrefix(value, "[") && strings.HasSuffix(value, "]") {
			inner := strings.TrimSpace(value[1 : len(value)-1])
			if inner == "" {
				fields[key] = nil
				continue
			}
			for _, part := range splitInlineList(inner) {
				if scalar := parseScalar(part); scalar != "" {
					fields[key] = append(fields[key], scalar)
				}
			}
			continue
		}
		if value == "|" || value == ">" {
			continue
		}
		if scalar := parseScalar(value); scalar != "" {
			fields[key] = append(fields[key], scalar)
		}
	}
	return fields, body, true
}

func splitInlineList(value string) []string {
	var parts []string
	var buf strings.Builder
	var quote rune
	escaped := false
	for _, r := range value {
		if escaped {
			buf.WriteRune(r)
			escaped = false
			continue
		}
		if r == '\\' && quote == '"' {
			buf.WriteRune(r)
			escaped = true
			continue
		}
		if quote != 0 {
			buf.WriteRune(r)
			if r == quote {
				quote = 0
			}
			continue
		}
		if r == '"' || r == '\'' {
			quote = r
			buf.WriteRune(r)
			continue
		}
		if r == ',' {
			parts = append(parts, buf.String())
			buf.Reset()
			continue
		}
		buf.WriteRune(r)
	}
	if strings.TrimSpace(buf.String()) != "" {
		parts = append(parts, buf.String())
	}
	return parts
}

func parseScalar(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		value = value[1 : len(value)-1]
		value = strings.ReplaceAll(value, `\"`, `"`)
		value = strings.ReplaceAll(value, `\\`, `\`)
		return strings.TrimSpace(value)
	}
	if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
		value = value[1 : len(value)-1]
		value = strings.ReplaceAll(value, `''`, `'`)
		return strings.TrimSpace(value)
	}
	return strings.TrimSpace(value)
}

func firstValue(fields map[string][]string, keys ...string) string {
	for _, key := range keys {
		if values := fields[key]; len(values) > 0 {
			for _, value := range values {
				if strings.TrimSpace(value) != "" {
					return strings.TrimSpace(value)
				}
			}
		}
	}
	return ""
}

func collectValues(fields map[string][]string, keys ...string) []string {
	var out []string
	for _, key := range keys {
		for _, value := range fields[key] {
			value = strings.TrimSpace(value)
			if value == "" {
				continue
			}
			if strings.Contains(value, ",") && !strings.Contains(value, "://") && !strings.HasSuffix(value, ".md") {
				for _, part := range strings.Split(value, ",") {
					if p := strings.TrimSpace(part); p != "" {
						out = append(out, p)
					}
				}
				continue
			}
			out = append(out, value)
		}
	}
	return uniquePreserve(out)
}

func firstHeading(body string) string {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "# "))
		}
	}
	return ""
}

func extractDay(fields map[string][]string, relPath string, provenance []string) string {
	for _, key := range []string{"captured_at", "date", "created_at", "updated_at", "day"} {
		if values := fields[key]; len(values) > 0 {
			value := strings.TrimSpace(values[0])
			if dateOnly.MatchString(value) {
				return value[:10]
			}
			for _, layout := range []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
				if t, err := time.Parse(layout, value); err == nil {
					return t.Format("2006-01-02")
				}
			}
		}
	}
	if match := dateInName.FindString(relPath); match != "" {
		return match
	}
	for _, ref := range provenance {
		if match := dateInName.FindString(ref); match != "" {
			return match
		}
	}
	return ""
}

func initialLifecycle(status string, legacy bool) string {
	switch status {
	case "fresh", "auto_promoted":
		return "fresh"
	case "synthesized":
		return "synthesized"
	case "consolidated":
		return "consolidated"
	case "superseded":
		return "superseded"
	case "":
		if legacy {
			return "legacy"
		}
		return "active"
	case "promoted", "active", "approved":
		return "active"
	default:
		return status
	}
}

func isPathReference(value string) bool {
	value = strings.TrimSpace(strings.Trim(value, "`\"'"))
	if value == "" || strings.Contains(value, "://") {
		return false
	}
	lower := strings.ToLower(value)
	for _, prefix := range knownLayers {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	if strings.HasPrefix(value, "/") || strings.HasPrefix(value, "~") || strings.HasPrefix(value, "../") || strings.HasPrefix(value, `..\`) {
		return strings.HasSuffix(lower, ".md") || strings.Contains(value, "/")
	}
	return strings.HasSuffix(lower, ".md")
}

func normalizeRef(value string) string {
	value = strings.TrimSpace(value)
	value = strings.Trim(value, "`\"'")
	if idx := strings.Index(value, "#"); idx >= 0 {
		value = value[:idx]
	}
	value = strings.ReplaceAll(value, `\`, "/")
	return strings.TrimSpace(value)
}

func verifyDocumentSources(root string, doc *document) {
	for _, ref := range doc.pathRefs {
		check := SourceCheck{Path: doc.path, Source: ref}
		status, detail := verifyRepoRef(root, ref)
		check.Status = status
		check.Detail = detail
		doc.sourceChecks = append(doc.sourceChecks, check)
		switch status {
		case "verified":
			doc.verified = append(doc.verified, ref)
		case "missing":
			doc.missing = append(doc.missing, ref)
		case "invalid":
			doc.invalidSrc = append(doc.invalidSrc, ref)
		}
	}
	doc.verified = uniqueSorted(doc.verified)
	doc.missing = uniqueSorted(doc.missing)
	doc.invalidSrc = uniqueSorted(doc.invalidSrc)
}

func verifyRepoRef(root, ref string) (string, string) {
	if ref == "" {
		return "invalid", "empty reference"
	}
	if filepath.IsAbs(ref) || strings.HasPrefix(ref, "/") || strings.HasPrefix(ref, "~") {
		return "invalid", "absolute path is not allowed"
	}
	cleaned := filepath.ToSlash(filepath.Clean(ref))
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "invalid", "path escapes repository"
	}
	segments := strings.Split(cleaned, "/")
	for _, segment := range segments {
		if segment == ".." {
			return "invalid", "path escapes repository"
		}
		if strings.EqualFold(segment, "quarantine") {
			return "invalid", "quarantine is excluded"
		}
	}
	target := root
	for i, segment := range segments {
		target = filepath.Join(target, segment)
		info, err := os.Lstat(target)
		if os.IsNotExist(err) {
			return "missing", "source file not found"
		}
		if err != nil || info.Mode()&os.ModeSymlink != 0 {
			return "invalid", "unsafe or inaccessible source"
		}
		if i == len(segments)-1 && !info.Mode().IsRegular() {
			return "invalid", "not a regular file"
		}
	}
	return "verified", ""
}

func resolveSupersedes(docs []*document) (SupersedesReport, []Issue) {
	report := SupersedesReport{
		Edges:       []SupersedeEdge{},
		InvalidRefs: []RefIssue{},
		Conflicts:   []Conflict{},
	}
	var issues []Issue

	byPath := make(map[string]*document, len(docs))
	byID := make(map[string][]*document)
	for _, doc := range docs {
		byPath[doc.path] = doc
		if doc.id != "" {
			key := strings.ToLower(doc.id)
			byID[key] = append(byID[key], doc)
		}
	}
	ids := make([]string, 0, len(byID))
	for key := range byID {
		ids = append(ids, key)
	}
	sort.Strings(ids)
	for _, key := range ids {
		matches := byID[key]
		if len(matches) > 1 {
			paths := make([]string, 0, len(matches))
			for _, m := range matches {
				paths = append(paths, m.path)
			}
			sort.Strings(paths)
			message := fmt.Sprintf("duplicate explicit id %q", key)
			report.Conflicts = append(report.Conflicts, Conflict{Type: "duplicate_id", Paths: paths, Ref: key, Message: message})
			for _, p := range paths {
				issues = append(issues, Issue{Type: "duplicate_id", Path: p, Ref: key, Message: message, Paths: paths})
			}
		}
	}

	edges := map[string]SupersedeEdge{}
	for _, doc := range docs {
		for _, raw := range doc.supersedes {
			ref := normalizeRef(raw)
			if ref == "" {
				continue
			}
			target, status := resolveSupersedeTarget(ref, doc, byPath, byID)
			switch status {
			case "ok":
				if inactive(doc.status) || !sameContext(doc, target) {
					issues = append(issues, Issue{Type: "context_mismatch", Path: doc.path, Ref: raw, Message: "Review incompatible replacement"})
					report.Conflicts = append(report.Conflicts, Conflict{Type: "context_mismatch", Paths: []string{doc.path, target.path}, Ref: raw, Message: "inactive replacement or different topic or scope"})
					continue
				}
				key := doc.path + "\x00" + target.path
				if _, exists := edges[key]; !exists {
					edges[key] = SupersedeEdge{From: doc.path, To: target.path, Ref: raw}
				}
			case "self":
				doc.invalidSuper = append(doc.invalidSuper, raw)
				msg := fmt.Sprintf("self-reference in supersedes: %s", raw)
				issue := Issue{Type: "invalid_reference", Path: doc.path, Ref: raw, Message: msg}
				issues = append(issues, issue)
				report.InvalidRefs = append(report.InvalidRefs, RefIssue{Path: doc.path, Ref: raw, Message: msg})
			case "ambiguous":
				msg := fmt.Sprintf("ambiguous explicit id reference in supersedes: %s", raw)
				report.Conflicts = append(report.Conflicts, Conflict{Type: "ambiguous_reference", Paths: []string{doc.path}, Ref: raw, Message: msg})
				issues = append(issues, Issue{Type: "supersedes_conflict", Path: doc.path, Ref: raw, Message: msg})
				doc.invalidSuper = append(doc.invalidSuper, raw)
			default:
				doc.invalidSuper = append(doc.invalidSuper, raw)
				msg := fmt.Sprintf("invalid supersedes reference: %s", raw)
				issue := Issue{Type: "invalid_reference", Path: doc.path, Ref: raw, Message: msg}
				issues = append(issues, issue)
				report.InvalidRefs = append(report.InvalidRefs, RefIssue{Path: doc.path, Ref: raw, Message: msg})
			}
		}
	}

	// Convert map to deterministic slice.
	edgeList := make([]SupersedeEdge, 0, len(edges))
	for _, edge := range edges {
		edgeList = append(edgeList, edge)
	}
	sort.Slice(edgeList, func(i, j int) bool {
		if edgeList[i].From != edgeList[j].From {
			return edgeList[i].From < edgeList[j].From
		}
		return edgeList[i].To < edgeList[j].To
	})

	// Remove edges that participate in a cycle. Conflicting lineage must not
	// silently hide either memory; both sides remain active for review.
	adj := map[string][]string{}
	for _, edge := range edgeList {
		adj[edge.From] = append(adj[edge.From], edge.To)
	}
	kept := make([]SupersedeEdge, 0, len(edgeList))
	for _, edge := range edgeList {
		if reachable(adj, edge.To, edge.From) {
			msg := fmt.Sprintf("supersedes cycle involving %s and %s", edge.From, edge.To)
			conflict := Conflict{Type: "supersedes_cycle", Paths: uniqueSorted([]string{edge.From, edge.To}), Ref: edge.Ref, Message: msg}
			if !containsConflict(report.Conflicts, conflict) {
				report.Conflicts = append(report.Conflicts, conflict)
			}
			issues = append(issues, Issue{Type: "supersedes_conflict", Path: edge.From, Ref: edge.Ref, Message: msg, Paths: []string{edge.From, edge.To}})
			continue
		}
		kept = append(kept, edge)
	}
	report.Edges = kept

	for _, edge := range kept {
		target := byPath[edge.To]
		if target == nil {
			continue
		}
		target.supersededBy = append(target.supersededBy, edge.From)
		target.superseded = true
		if target.lifecycle != "superseded" {
			target.lifecycle = "superseded"
		}
	}
	for _, doc := range docs {
		doc.supersededBy = uniqueSorted(doc.supersededBy)
		doc.invalidSuper = uniqueSorted(doc.invalidSuper)
		if doc.status == "superseded" {
			doc.superseded = true
			doc.lifecycle = "superseded"
		}
	}
	sort.Slice(report.InvalidRefs, func(i, j int) bool {
		if report.InvalidRefs[i].Path != report.InvalidRefs[j].Path {
			return report.InvalidRefs[i].Path < report.InvalidRefs[j].Path
		}
		return report.InvalidRefs[i].Ref < report.InvalidRefs[j].Ref
	})
	sort.Slice(report.Conflicts, func(i, j int) bool {
		if report.Conflicts[i].Type != report.Conflicts[j].Type {
			return report.Conflicts[i].Type < report.Conflicts[j].Type
		}
		return strings.Join(report.Conflicts[i].Paths, ",") < strings.Join(report.Conflicts[j].Paths, ",")
	})
	return report, issues
}

func containsConflict(existing []Conflict, candidate Conflict) bool {
	for _, c := range existing {
		if c.Type == candidate.Type && c.Ref == candidate.Ref && strings.Join(c.Paths, ",") == strings.Join(candidate.Paths, ",") {
			return true
		}
	}
	return false
}

func resolveSupersedeTarget(ref string, source *document, byPath map[string]*document, byID map[string][]*document) (*document, string) {
	// Reject path escapes and quarantine references before resolution.
	lower := strings.ToLower(ref)
	if strings.Contains(lower, "quarantine/") || strings.Contains(lower, "quarantine\\") {
		return nil, "invalid"
	}
	unescaped := strings.ReplaceAll(ref, `\`, "/")
	if strings.HasPrefix(unescaped, "/") || strings.HasPrefix(unescaped, "~") || filepath.IsAbs(unescaped) {
		return nil, "invalid"
	}
	segments := strings.Split(unescaped, "/")
	for _, segment := range segments {
		if segment == ".." {
			return nil, "invalid"
		}
	}
	pathLike := strings.Contains(unescaped, "/") || strings.HasSuffix(strings.ToLower(unescaped), ".md")
	if pathLike {
		candidate := unescaped
		if !strings.HasPrefix(candidate, "experience/") {
			candidate = "experience/" + candidate
		}
		candidate = filepath.ToSlash(filepath.Clean(candidate))
		if target := byPath[candidate]; target != nil {
			if target.path == source.path {
				return nil, "self"
			}
			return target, "ok"
		}
		return nil, "invalid"
	}
	// Otherwise only explicit IDs from front matter are accepted. No title,
	// filename, or fuzzy guessing.
	matches := byID[strings.ToLower(ref)]
	if len(matches) == 1 {
		if matches[0].path == source.path {
			return nil, "self"
		}
		return matches[0], "ok"
	}
	if len(matches) > 1 {
		return nil, "ambiguous"
	}
	// Also accept an exact explicit path if a file is addressed without .md
	// prefix only when an explicit id matches above; otherwise invalid.
	return nil, "invalid"
}

func reachable(adj map[string][]string, start, goal string) bool {
	if start == goal {
		return true
	}
	seen := map[string]bool{}
	var stack []string
	stack = append(stack, start)
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[node] {
			continue
		}
		seen[node] = true
		for _, next := range adj[node] {
			if next == goal {
				return true
			}
			if !seen[next] {
				stack = append(stack, next)
			}
		}
	}
	return false
}

func matchesFilters(doc *document, opts Options) bool {
	topic := strings.ToLower(strings.TrimSpace(opts.Topic))
	if topic != "" {
		matched := false
		for _, value := range doc.topics {
			if strings.EqualFold(value, topic) {
				matched = true
				break
			}
		}

		if !matched {
			return false
		}
	}
	scope := strings.ToLower(strings.TrimSpace(opts.Scope))
	if scope != "" {
		matched := false
		for _, value := range doc.scopes {
			v := strings.ToLower(strings.TrimSpace(value))
			if v == scope || v == "project:"+scope {
				matched = true
				break
			}
		}

		if !matched {
			return false
		}
	}
	return true
}

// Preserve declared boundaries even when the text is identical.
func sameContext(a, b *document) bool {
	return strings.Join(a.scopes, "\x00") == strings.Join(b.scopes, "\x00") && strings.Join(a.topics, "\x00") == strings.Join(b.topics, "\x00")
}

func buildDuplicateGroups(docs []*document) []DuplicateGroup {
	if len(docs) < 2 {
		return []DuplicateGroup{}
	}
	ordered := make([]*document, len(docs))
	copy(ordered, docs)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].path < ordered[j].path })

	texts := make([]string, len(ordered))
	tokens := make([]map[string]struct{}, len(ordered))
	for i, doc := range ordered {
		texts[i] = similarityText(doc.body)
		tokens[i] = textutil.TokenSet(texts[i])
	}
	parent := make([]int, len(ordered))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(x int) int {
		for parent[x] != x {
			parent[x] = parent[parent[x]]
			x = parent[x]
		}
		return x
	}
	union := func(a, b int) {
		ra, rb := find(a), find(b)
		if ra != rb {
			if ra < rb {
				parent[rb] = ra
			} else {
				parent[ra] = rb
			}
		}
	}
	for i := 0; i < len(ordered); i++ {
		for j := i + 1; j < len(ordered); j++ {
			a, b := ordered[i], ordered[j]
			if slices.Contains(a.pathRefs, b.path) || slices.Contains(b.pathRefs, a.path) || a.superseded || b.superseded || inactive(a.status) || inactive(b.status) {
				continue
			}
			if !sameContext(a, b) {
				continue
			}
			reason := duplicateReason(texts[i], tokens[i], texts[j], tokens[j])
			if reason == "" {
				continue
			}
			union(i, j)
		}
	}
	clusters := map[int][]int{}
	for i := range ordered {
		root := find(i)
		clusters[root] = append(clusters[root], i)
	}
	var roots []int
	for root, members := range clusters {
		if len(members) > 1 {
			roots = append(roots, root)
		}
	}
	sort.Ints(roots)

	groups := make([]DuplicateGroup, 0, len(roots))
	for _, root := range roots {
		members := clusters[root]
		sort.Ints(members)
		reason := "similar_content"
		allExact := true
		for a := 0; a < len(members); a++ {
			for b := a + 1; b < len(members); b++ {
				if texts[members[a]] != texts[members[b]] {
					allExact = false
				}
			}
		}
		if allExact {
			reason = "exact_duplicate"
		}
		group := DuplicateGroup{
			ID:        fmt.Sprintf("duplicate-%d", len(groups)+1),
			Reason:    reason,
			Action:    "review_only",
			AutoMerge: false,
		}
		daySet := map[string]bool{}
		provSet := map[string]bool{}
		for _, idx := range members {
			doc := ordered[idx]
			member := GroupMember{
				Path:       doc.path,
				Day:        doc.day,
				ID:         doc.id,
				Lifecycle:  doc.lifecycle,
				Status:     doc.status,
				Provenance: append([]string(nil), doc.provenance...),
				Sources:    append([]string(nil), doc.provenance...),
			}
			group.Members = append(group.Members, member)
			if doc.day != "" {
				daySet[doc.day] = true
			}
			for _, p := range doc.provenance {
				provSet[p] = true
			}
		}
		for day := range daySet {
			group.Days = append(group.Days, day)
		}
		sort.Strings(group.Days)
		for p := range provSet {
			group.Provenance = append(group.Provenance, p)
		}
		sort.Strings(group.Provenance)
		group.CrossDay = len(group.Days) > 1
		groups = append(groups, group)
	}
	return groups
}

func similarityText(body string) string {
	var kept []string
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "Source:") || strings.HasPrefix(trimmed, "Sources:") {
			continue
		}
		trimmed = strings.TrimSpace(strings.TrimLeft(trimmed, "#*-+> \t"))
		if trimmed == "" {
			continue
		}
		kept = append(kept, trimmed)
	}
	joined := strings.ToLower(strings.Join(kept, " "))
	out := make([]rune, 0, len(joined))
	space := false
	for _, r := range joined {
		if unicode.IsSpace(r) {
			if !space && len(out) > 0 {
				out = append(out, ' ')
				space = true
			}
			continue
		}
		space = false
		out = append(out, r)
	}
	return strings.TrimSpace(string(out))
}

func duplicateReason(aText string, aTokens map[string]struct{}, bText string, bTokens map[string]struct{}) string {
	if aText == "" || bText == "" {
		return ""
	}
	if aText == bText {
		return "exact_duplicate"
	}
	if len(aTokens) < 3 || len(bTokens) < 3 {
		return ""
	}
	if textutil.Jaccard(aTokens, bTokens) >= 0.80 {
		return "similar_content"
	}
	return ""
}

func uniqueSorted(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func uniquePreserve(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

// MarshalJSONReport formats a report as deterministic indented JSON.
func (r Report) JSON() ([]byte, error) {
	content, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(content, '\n'), nil
}
