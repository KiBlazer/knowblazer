package capture

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/knowblazer/knowblazer/internal/textutil"
)

const (
	// CodeLowInformation marks a capture whose body has almost no durable signal.
	CodeLowInformation = "low_information"
	// CodeUnverified marks content that explicitly advertises uncertainty or
	// still needs verification.
	CodeUnverified = "unverified"
	// CodeExactDuplicate marks a body identical to an existing memory.
	CodeExactDuplicate = "exact_duplicate"
	// CodeSimilarDuplicate marks a body with high token overlap with an existing memory.
	CodeSimilarDuplicate = "similar_duplicate"
)

const (
	minInformativeTerms = 4
	minInformativeRunes = 10
	similarThreshold    = 0.85
)

// Issue is one privacy-safe, actionable quality finding. It never carries raw
// note content or snippets; Reference is an optional repository-relative path
// pointing at the related existing memory.
type Issue struct {
	Code      string `json:"code"`
	Reason    string `json:"reason"`
	Reference string `json:"-"`
}

// QualityError is returned when strict quality checks reject a capture before
// any target file or directory is created.
type QualityError struct {
	Issues []Issue
}

func (e *QualityError) Error() string {
	if e == nil || len(e.Issues) == 0 {
		return "capture rejected by strict quality checks"
	}
	parts := make([]string, 0, len(e.Issues))
	for _, issue := range e.Issues {
		parts = append(parts, issue.Code+": "+issue.Reason)
	}
	return "capture rejected by strict quality checks: " + strings.Join(parts, "; ")
}

var (
	unverifiedMarker = regexp.MustCompile(`(?i)未验证|尚未核实|待验证|待核实|\b(unverified|unconfirmed|needs?\s+verification|verify\s+later|to\s+be\s+verified|todo\s*:?\s*verify|speculative|speculation)\b`)
	fillerTerms      = map[string]bool{
		"memory": true, "note": true, "notes": true, "test": true, "todo": true,
		"stuff": true, "thing": true, "things": true, "hello": true, "world": true,
		"ok": true, "okay": true, "yes": true, "example": true, "placeholder": true,
		"tbd": true, "fixme": true, "update": true, "later": true, "this": true,
		"that": true, "the": true, "and": true, "for": true, "with": true,
	}
)

func strictQualityEnabled(opts Options) bool {
	if opts.StrictQuality {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("KNOWBLAZER_CAPTURE_STRICT"))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

func qualityIssues(repoRoot string, content []byte) []Issue {
	body := stripCaptureFrontMatter(string(content))
	issues := make([]Issue, 0, 3)
	if issue, ok := lowInformationIssue(body); ok {
		issues = append(issues, issue)
	}
	if issue, ok := unverifiedIssue(string(content), body); ok {
		issues = append(issues, issue)
	}
	issues = append(issues, duplicateIssues(repoRoot, body)...)
	return issues
}

func lowInformationIssue(body string) (Issue, bool) {
	terms := textutil.Tokenize(body)
	informative := 0
	hasWord := false
	for _, term := range terms {
		if fillerTerms[term] {
			continue
		}
		informative++
		if len([]rune(term)) >= 2 {
			hasWord = true
		}
	}
	runes := 0
	for _, r := range body {
		if r == '#' || r == '*' || r == '-' || r == '`' || r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			continue
		}
		runes++
	}
	if informative < minInformativeTerms || runes < minInformativeRunes || (len(terms) > 0 && !hasWord) {
		return Issue{
			Code:   CodeLowInformation,
			Reason: fmt.Sprintf("Low information: body has too little durable detail (%d distinct informative term(s), minimum %d); add concrete context, steps, or outcomes.", informative, minInformativeTerms),
		}, true
	}
	return Issue{}, false
}

func unverifiedIssue(content string, body string) (Issue, bool) {
	if !frontMatterExplicitlyUnverified(content) && hasVerificationEvidence(content) {
		return Issue{}, false
	}
	if frontMatterExplicitlyUnverified(content) || unverifiedMarker.MatchString(body) {
		return Issue{
			Code:   CodeUnverified,
			Reason: "Unverified content: confirm it against a source and add evidence before relying on it.",
		}, true
	}
	return Issue{}, false
}

func hasVerificationEvidence(content string) bool {
	fm, ok := captureFrontMatter(content)
	if !ok {
		return false
	}
	for _, line := range strings.Split(fm, "\n") {
		key, value, found := strings.Cut(strings.TrimSpace(line), ":")
		if !found {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.ToLower(strings.Trim(strings.TrimSpace(value), `"'`))
		switch key {
		case "verified":
			if value == "true" || value == "yes" {
				return true
			}
		case "verified_at", "verified_by":
			if value != "" && value != "false" && value != "unverified" {
				return true
			}
		case "status":
			if value == "verified" {
				return true
			}
		}
	}
	return false
}

func frontMatterExplicitlyUnverified(content string) bool {
	fm, ok := captureFrontMatter(content)
	if !ok {
		return false
	}
	for _, line := range strings.Split(fm, "\n") {
		key, value, found := strings.Cut(strings.TrimSpace(line), ":")
		if !found {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.ToLower(strings.Trim(strings.TrimSpace(value), `"'`))
		switch key {
		case "verified":
			if value == "false" || value == "no" {
				return true
			}
		case "verification", "status":
			if value == "unverified" || value == "pending" {
				return true
			}
		}
	}
	return false
}

func duplicateIssues(repoRoot string, body string) []Issue {
	newTokens := textutil.TokenSet(body)
	normalized := normalizeBody(body)
	bestSimilar := 0.0
	bestSimilarRef := ""

	var duplicateIssue *Issue
	_ = filepath.WalkDir(repoRoot, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			if filepath.Clean(path) != filepath.Clean(repoRoot) && filepath.Dir(path) == filepath.Clean(repoRoot) && entry.Name() != "experience" && entry.Name() != "inbox" {
				return filepath.SkipDir
			}
			if shouldSkipQualityDir(entry.Name(), path, repoRoot) {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() || !strings.EqualFold(filepath.Ext(path), ".md") || strings.EqualFold(entry.Name(), "README.md") {
			return nil
		}
		rel, err := filepath.Rel(repoRoot, path)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if strings.Contains("/"+rel+"/", "/inbox/rejected/") {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		existingBody := stripCaptureFrontMatter(string(content))
		if normalized != "" && normalizeBody(existingBody) == normalized {
			issue := Issue{
				Code:      CodeExactDuplicate,
				Reason:    "Exact duplicate. Review the existing memory before saving.",
				Reference: rel,
			}
			duplicateIssue = &issue
			return filepath.SkipAll
		}
		existingTokens := textutil.TokenSet(existingBody)
		if len(newTokens) >= minInformativeTerms && len(existingTokens) >= minInformativeTerms {
			score := textutil.Jaccard(newTokens, existingTokens)
			if score >= similarThreshold && score > bestSimilar {
				bestSimilar = score
				bestSimilarRef = rel
			}
		}
		return nil
	})
	if duplicateIssue != nil {
		return []Issue{*duplicateIssue}
	}
	if bestSimilarRef != "" {
		return []Issue{{
			Code:      CodeSimilarDuplicate,
			Reason:    fmt.Sprintf("Similar to an existing memory (%.0f%% token overlap); review and merge distinct details rather than duplicating it.", bestSimilar*100),
			Reference: bestSimilarRef,
		}}
	}
	return nil
}

func shouldSkipQualityDir(name string, path string, repoRoot string) bool {
	switch name {
	case ".git", "quarantine", ".knowblazer", "node_modules", "recall":
		return true
	}
	if filepath.Clean(path) == filepath.Clean(repoRoot) {
		return false
	}
	rel, err := filepath.Rel(repoRoot, path)
	if err != nil {
		return false
	}
	return strings.HasPrefix(filepath.ToSlash(rel), "inbox/rejected")
}

func normalizeBody(body string) string {
	return strings.Join(strings.Fields(strings.ToLower(body)), " ")
}

func captureFrontMatter(content string) (string, bool) {
	if !strings.HasPrefix(content, "---\n") {
		return "", false
	}
	rest := content[4:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return "", false
	}
	return rest[:end], true
}

func stripCaptureFrontMatter(content string) string {
	if !strings.HasPrefix(content, "---\n") {
		return content
	}
	rest := content[4:]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return content
	}
	after := rest[end+4:]
	after = strings.TrimPrefix(after, "\n")
	return after
}
