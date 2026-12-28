package recall

import (
	"regexp"
	"strings"
)

var (
	evidenceScopeLine    = regexp.MustCompile(`(?im)^[\t ]*(?:[-*][\t ]+)?(?:project|projects|scope|scopes|所属项目|项目)[\t ]*[:=：][\t ]*(.+?)[\t ]*$`)
	evidenceScopeSplit   = regexp.MustCompile(`[,;|]`)
	evidenceScopePrefix  = regexp.MustCompile(`(?i)^(?:project|项目)[\t ]*[:/：][\t ]*`)
	evidenceScopeName    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
	evidenceStatusLine   = regexp.MustCompile(`(?im)^[ \t]*(status|状态)[ \t]*[:=：][ \t]*["']?(obsolete|outdated|deprecated|superseded|retracted|withdrawn|revoked|invalid|作废|已废弃|已过时|已撤回|已失效)["']?[ \t]*\r?$`)
	evidenceLeadingStale = regexp.MustCompile(`(?i)^(obsolete|outdated|deprecated|retracted|superseded|withdrawn|已废弃|已过时|已撤回|已作废|已失效)[ \t]*[:：.!。]`)
	evidenceSelfObsolete = regexp.MustCompile(`(?i)\b(this|the) (note|section|guidance|advice|claim|document|memory|entry|statement|conclusion) (is|was|has been) (obsolete|outdated|deprecated|superseded|retracted|withdrawn|revoked|invalid|no longer valid)\b`)
	evidenceZHStale      = regexp.MustCompile(`(本条|本节|本文档|本说明|本记录|本结论|该结论|该说法)(说明|内容|记录)?已(废弃|过时|作废|撤回|失效)`)
	evidenceQueryHistory = regexp.MustCompile(`(?i)\b(?:old|older|legacy|previous|previously|formerly|historical|history|original|originally|past|deprecated|obsolete|retired|archived|superseded|was|were|used to)\b|历史|曾经|以前|旧版|最初|原来|过去|之前|此前|已废弃|已过时|过时|废弃|当时`)
)

func explicitEvidenceScopes(body string) []string {
	var out []string
	for _, m := range evidenceScopeLine.FindAllStringSubmatch(body, -1) {
		val := strings.Trim(strings.TrimSpace(m[1]), "[]")
		for _, part := range evidenceScopeSplit.Split(val, -1) {
			part = strings.TrimSpace(part)
			part = evidenceScopePrefix.ReplaceAllString(part, "")
			part = strings.Trim(part, " \t\"'`")
			part = strings.TrimRight(part, ".,;")
			if part == "" {
				continue
			}
			if strings.EqualFold(part, "all") || strings.EqualFold(part, "global") || part == "*" || strings.EqualFold(part, "any") {
				return nil
			}
			if evidenceScopeName.MatchString(part) {
				out = append(out, strings.ToLower(part))
			}
		}
	}
	return out
}

func evidenceScopeConflict(project, body string) bool {
	project = strings.TrimSpace(project)
	if project == "" {
		return false
	}
	scopes := explicitEvidenceScopes(body)
	if len(scopes) == 0 {
		return false
	}
	want := strings.ToLower(project)
	for _, got := range scopes {
		if got == want {
			return false
		}
	}
	return true
}

func evidenceStale(query, body string) bool {
	if evidenceQueryHistory.MatchString(query) {
		return false
	}
	return evidenceStatusLine.MatchString(body) || evidenceLeadingStale.MatchString(strings.TrimLeft(body, " \t\r\n")) ||
		evidenceSelfObsolete.MatchString(body) || evidenceZHStale.MatchString(body)
}

// sectionEvidence evaluates one section independently of scores or sibling
// sections. Incompatible means an explicit reason to veto the section; generic
// or ambiguous overlap stays false,false.
func sectionEvidence(query, project, body string) (strong bool, incompatible bool) {
	if strings.TrimSpace(query) == "" || strings.TrimSpace(body) == "" {
		return false, false
	}
	if evidenceScopeConflict(project, body) || evidenceStale(query, body) {
		return false, true
	}
	if !sectionLexical(query, project, body) {
		return false, false
	}
	if factCompatible(query, body) {
		return true, false
	}
	// A paragraph can discuss a URL, version or missing documentation
	// without being asked to provide that precise fact. Abstain on ambiguity.
	return false, factNumQ.MatchString(query) || directFactQuestion.MatchString(query)
}

// Keep the v3 group policy unchanged. Only section mode expands words
// from body identifiers and strips conversational framing from questions.
var directFactQuestion = regexp.MustCompile(`(?i)\b(what|which|where) (is|are|was|version|url|link)\b|(?:版本号|网址|链接|域名)(?:是|为)?(?:什么|多少|哪个|哪里)[?？]?$`)
var sectionFraming = regexp.MustCompile(`(?i)\b(reads?|configured?|default|current|value|please|tell|show|explain|specify)\b|多少|请问|改成|改为|应该|目前|当前|怎么|怎样|哪里|哪个|是否`)
var sectionQuestion = regexp.MustCompile(`(?i)\b(what|which|why|how|when|where)\b|[?？]`)

func sectionLexical(query, project, body string) bool {
	query = strings.ReplaceAll(query, "\\", "/")
	body = strings.ReplaceAll(body, "\\", "/")
	q := supportQuery(sectionFraming.ReplaceAllString(query, " "), project)
	b := supportFeatures(body)
	for feature := range b {
		if strings.HasPrefix(feature, "id:") {
			for _, part := range strings.FieldsFunc(feature[3:], func(r rune) bool { return strings.ContainsRune("_/.:", r) }) {
				if len(part) >= 2 {
					b["w:"+part] = struct{}{}
				}
			}
		}
	}
	if supportsFeatures(q, b) {
		return true
	}
	matches := 0
	for f := range q {
		_, ok := b[f]
		if len(q) == 1 {
			return ok && (strings.HasPrefix(f, "zh:") || sectionQuestion.MatchString(query))
		}
		if !strings.HasPrefix(f, "zh:") {
			return false
		}
		if ok {
			matches++
		}
	}
	return matches >= 2 && matches*3 >= len(q)*2
}
