package recall

import (
	"regexp"
	"strings"
	"time"
)

// Restrict this experimental heuristic to dated, attributable statements.
// Ambiguous prose and unparseable provenance always retain the older section.
var (
	sourceStatement = regexp.MustCompile("^Source: `experience/auto/([0-9]{4}-[0-9]{2}-[0-9]{2}-[0-9]{6})-[^/\x60\n]+`\n\n([A-Za-z][A-Za-z0-9_-]*)[ :]+([^.!?\n]+)")
	replacement     = regexp.MustCompile(`(?i)\bsupersedes\b.*?\bnot\s+([a-z][a-z0-9_-]*(?:\s+[a-z][a-z0-9_-]*){1,4})$`)
	historical      = regexp.MustCompile(`(?i)历史|曾经|以前|旧版|最初|原来|过去|\b(previously|originally|historical|history|formerly)\b`)
	contextTerm     = regexp.MustCompile(`[a-z0-9]{4,}`)
	clause          = regexp.MustCompile(`[,;]`)
	deniedChange    = regexp.MustCompile(`(?i)\b(no|not|never|without)\b.*\bsupersedes\b`)
	negation        = regexp.MustCompile(`(?i)\b(not|never|avoid|without|no|deprecated|supersedes)\b`)
)

// Require shared subject vocabulary beyond the project and the disputed phrase.
func sharesSubject(a, b, phrase string) bool {
	terms := func(v string) []string {
		return contextTerm.FindAllString(strings.ReplaceAll(strings.ToLower(v), strings.ToLower(phrase), ""), -1)
	}
	left := map[string]bool{}
	for _, word := range terms(a) {
		switch word {
		case "uses", "used", "must", "should", "with", "from", "prior", "supersedes", "only", "instead", "previous", "this", "that", "decision", "changed", "guidance", "default":
		default:
			left[word] = true
		}
	}
	for _, word := range terms(b) {
		if left[word] {
			return true
		}
	}
	return false
}

func supersededBy(query, newer, older string) bool {
	if historical.MatchString(query) {
		return false
	}
	n, o := sourceStatement.FindStringSubmatch(newer), sourceStatement.FindStringSubmatch(older)
	if n == nil || o == nil || !strings.EqualFold(n[2], o[2]) {
		return false
	}
	const layout = "2006-01-02-150405"
	nt, ne := time.Parse(layout, n[1])
	ot, oe := time.Parse(layout, o[1])
	if ne != nil || oe != nil || !nt.After(ot) || deniedChange.MatchString(n[3]) {
		return false
	}
	m := replacement.FindStringSubmatch(n[3])
	if m == nil {
		return false
	}
	phrase := regexp.QuoteMeta(m[1])
	if !regexp.MustCompile(`(?i)\b` + phrase + `\b`).MatchString(query) {
		return false
	}
	use := regexp.MustCompile(`(?i)\buses?\s+` + phrase + `\b`)
	for _, part := range clause.Split(o[3], -1) {
		if use.MatchString(part) && !negation.MatchString(part) && sharesSubject(n[3], part, m[1]) {
			return true
		}
	}
	return false
}
