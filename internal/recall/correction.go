package recall

import (
	"regexp"
	"strings"
	"time"
)

var (
	datedRecord        = regexp.MustCompile("^Source: `experience/auto/([0-9]{4}-[0-9]{2}-[0-9]{2}-[0-9]{6})-[^/\x60\n]+`\n\n")
	explicitCorrection = regexp.MustCompile(`(?i)^(?:correction to\s+|更正[：:]\s*)([a-z][a-z0-9_-]+)(?:[ :：]|$)`)
	withdrawal         = regexp.MustCompile(`(?i)\b(?:previous|earlier|prior|original) (?:claim|diagnosis|assumption|conclusion|attribution)\b[^!?。\n]*?\b(?:was|is) (?:unsupported|incorrect|wrong|retracted|unfounded)\b|(?:此前|之前|原先)(?:的)?(?:判断|说法|结论|归因)(?:有误|不成立|错误)`)
)

func datedText(body string) (time.Time, string) {
	m := datedRecord.FindStringSubmatch(body)
	if m == nil {
		return time.Time{}, ""
	}
	d, err := time.Parse("2006-01-02-150405", m[1])
	if err != nil {
		return time.Time{}, ""
	}
	text := strings.TrimPrefix(body, m[0])
	if i := strings.IndexAny(text, "\n。!?"); i >= 0 {
		text = text[:i]
	}
	if i := strings.Index(text, ". "); i >= 0 {
		text = text[:i]
	}
	return d, text
}

// Require an actual withdrawal in the leading statement. Mere recency,
// repeated project names and cross-file similarities do not authorize removal.
func corrects(query, newer, older string) bool {
	if historical.MatchString(query) {
		return false
	}
	nt, n := datedText(newer)
	scope := explicitCorrection.FindStringSubmatch(n)
	if scope == nil {
		return false
	}
	end := withdrawal.FindStringIndex(n)
	if end == nil {
		return false
	}
	ot, o := datedText(older)
	if ot.IsZero() || !nt.After(ot) || explicitCorrection.MatchString(o) {
		return false
	}
	fields := strings.FieldsFunc(o, func(r rune) bool { return strings.ContainsRune(" :：\t", r) })
	if len(fields) == 0 || !strings.EqualFold(scope[1], fields[0]) {
		return false
	}
	return sharedCorrectionAnchors(query, n[:end[1]], o, scope[1])
}

var correctionID = regexp.MustCompile(`[a-zA-Z0-9._-]+`)
var correctionLetter = regexp.MustCompile(`[a-zA-Z]`)

func correctionTerms(s string) map[string]bool {
	terms := map[string]bool{}
	for _, word := range correctionID.FindAllString(s, -1) {
		key := strings.ToLower(strings.Trim(word, "._-"))
		if len(key) < 3 || !correctionLetter.MatchString(key) {
			continue
		}
		switch key {
		case "the", "and", "for", "with", "that", "this", "from", "into", "what", "when", "where", "which", "who", "why", "how", "not", "but", "are", "was", "were", "has", "have", "had", "its", "our", "your", "their", "you", "they", "them", "will", "can", "could", "would", "should", "about", "than", "then", "there", "only", "after", "before", "without", "because", "earlier", "prior", "claim", "failed", "failure", "error", "issue", "problem":
		default:
			terms[key] = true
		}
	}
	return terms
}

func sharedCorrectionAnchors(query, newer, older, scope string) bool {
	q, n, o := correctionTerms(query), correctionTerms(newer), correctionTerms(older)
	drop := correctionTerms(scope)
	count, special := 0, false
	for term := range q {
		if !n[term] || !o[term] || drop[term] {
			continue
		}
		count++
		special = special || strings.ContainsAny(term, "._-0123456789")
	}
	return count >= 2 && special
}
