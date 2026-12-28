package recall

import (
	"regexp"
	"strings"
	"unicode"
)

// supportQuery extracts evidence independently of scores and corpus size.
// Features are unique normalized technical identifiers, meaningful English
// words (stopwords and generic support words removed), and meaningful Chinese
// bigrams. Query features absent from the body remain in the denominator.
func supportQuery(query, project string) map[string]struct{} {
	q := supportFeatures(query)
	if project != "" {
		delete(q, "id:"+supportNormalizeIdentifier(project))
		delete(q, "w:"+strings.ToLower(project))
	}
	return q
}

func supportedBy(q map[string]struct{}, body string) bool {
	if len(q) == 0 {
		return false
	}
	return supportsFeatures(q, supportFeatures(body))
}

func supportsFeatures(q, b map[string]struct{}) bool {
	if len(q) == 0 || len(b) == 0 {
		return false
	}
	matched, bonus, han := 0, 0, 0
	hasID, matchedID := false, false
	for f := range q {
		id := strings.HasPrefix(f, "id:")
		hasID = hasID || id
		if _, ok := b[f]; ok {
			matched++
			if strings.HasPrefix(f, "zh:") {
				han++
			}
			matchedID = matchedID || id
			// A multi-part identifier is more specific than one ordinary word.
			// Cap the bonus and count exact multi-part names as a strong anchor.
			if id && strings.Count(f, "_")+strings.Count(f, "/")+strings.Count(f, ".") >= 2 {
				bonus = 2
			}
		}
	}
	// A lone generic word or number is weak evidence. A compound identifier
	// must match as a unit, never as a bag of components.
	if hasID && !matchedID {
		return false
	}
	if len(q) == 1 {
		return matchedID
	}
	// Conversational questions add framing words absent from terse answers.
	// Require four distinct matches or an exact multi-part identifier for lower coverage.
	return matched*4 >= len(q)*3 || matched >= 4 && matched*2 >= len(q) ||
		matchedID && han >= 1 && matched*3 >= len(q) ||
		han >= 4 && matched*3 >= len(q) ||
		bonus > 0 && matched*2+bonus >= len(q) && (matched >= 2 || len(q) <= 3)
}

func supportFeatures(s string) map[string]struct{} {
	out := make(map[string]struct{})
	rs := []rune(s)
	for i := 0; i < len(rs); {
		if isHan(rs[i]) {
			j := i
			for j < len(rs) && isHan(rs[j]) {
				j++
			}
			addHanFeatures(rs[i:j], out)
			i = j
			continue
		}
		if isSupportWordRune(rs[i]) {
			j := i
			for j < len(rs) {
				if isSupportWordRune(rs[j]) {
					j++
					continue
				}
				if isSupportSep(rs[j]) && j+1 < len(rs) && isSupportWordRune(rs[j+1]) {
					j++
					continue
				}
				break
			}
			addSupportToken(string(rs[i:j]), out)
			i = j
			continue
		}
		i++
	}
	return out
}

func isHan(r rune) bool { return unicode.Is(unicode.Han, r) }

func isSupportWordRune(r rune) bool {
	return r <= unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) ||
		r > unicode.MaxASCII && unicode.IsLetter(r) && !isHan(r)
}

func isSupportSep(r rune) bool {
	switch r {
	case '_', '-', '.', '/', ':':
		return true
	}
	return false
}

func addSupportToken(raw string, out map[string]struct{}) {
	if raw == "" {
		return
	}
	if strings.ContainsAny(raw, "_-./:") || supportHasDigit(raw) || supportHasCamel(raw) {
		id := supportNormalizeIdentifier(raw)
		if id == "" || supportAllDigits(strings.TrimPrefix(id, "v")) {
			return
		}
		out["id:"+id] = struct{}{}
		return
	}
	w := strings.ToLower(raw)
	if len(w) < 2 || supportStopwords[w] || supportGenericEnglish[w] {
		return
	}
	// Fold regular English plurals only for non-identifier words.
	if len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && !strings.HasSuffix(w, "us") && !strings.HasSuffix(w, "is") {
		w = strings.TrimSuffix(w, "s")
	}
	out["w:"+w] = struct{}{}
}

func supportHasDigit(s string) bool {
	for _, r := range s {
		if unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

func supportHasCamel(s string) bool {
	rs := []rune(s)
	for i := 1; i < len(rs); i++ {
		if !unicode.IsUpper(rs[i]) {
			continue
		}
		prev := rs[i-1]
		if unicode.IsLower(prev) || unicode.IsDigit(prev) {
			return true
		}
		if unicode.IsUpper(prev) && i+1 < len(rs) && unicode.IsLower(rs[i+1]) {
			return true
		}
	}
	return false
}

func supportNormalizeIdentifier(raw string) string {
	rs := []rune(raw)
	var b strings.Builder
	for i, r := range rs {
		if r == '-' || r == '_' {
			if b.Len() > 0 && !strings.HasSuffix(b.String(), "_") {
				b.WriteByte('_')
			}
			continue
		}
		if unicode.IsUpper(r) {
			if i > 0 && b.Len() > 0 && !strings.HasSuffix(b.String(), "_") {
				prev := rs[i-1]
				nextLower := i+1 < len(rs) && unicode.IsLower(rs[i+1])
				if unicode.IsLower(prev) || unicode.IsDigit(prev) ||
					(unicode.IsUpper(prev) && nextLower) {
					b.WriteByte('_')
				}
			}
			r = unicode.ToLower(r)
		} else {
			r = unicode.ToLower(r)
		}
		b.WriteRune(r)
	}
	return strings.Trim(b.String(), "_")
}

func supportAllDigits(s string) bool {
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return s != ""
}

var supportStopwords = map[string]bool{
	"many": true, "much": true,
	"a": true, "an": true, "the": true, "and": true, "or": true, "but": true,
	"if": true, "then": true, "else": true, "for": true, "of": true, "to": true,
	"in": true, "on": true, "at": true, "by": true, "with": true, "from": true,
	"as": true, "is": true, "are": true, "was": true, "were": true, "be": true,
	"been": true, "being": true, "am": true, "do": true, "does": true, "did": true,
	"have": true, "has": true, "had": true, "will": true, "would": true,
	"shall": true, "should": true, "can": true, "could": true, "may": true,
	"might": true, "must": true, "this": true, "that": true, "these": true,
	"those": true, "it": true, "its": true, "we": true, "you": true, "your": true,
	"i": true, "me": true, "my": true, "our": true, "their": true, "they": true,
	"he": true, "she": true, "him": true, "her": true, "them": true, "there": true,
	"here": true, "what": true, "which": true, "who": true, "whom": true,
	"whose": true, "when": true, "where": true, "why": true, "how": true,
	"not": true, "no": true, "yes": true, "so": true, "than": true, "too": true,
	"very": true, "just": true, "also": true, "into": true, "onto": true,
	"about": true, "after": true, "before": true, "during": true, "over": true,
	"under": true, "between": true, "through": true, "per": true, "via": true,
	"up": true, "down": true, "out": true, "off": true, "again": true,
	"once": true, "all": true, "any": true, "both": true, "each": true,
	"few": true, "more": true, "most": true, "other": true, "some": true,
	"such": true, "only": true, "own": true, "same": true, "s": true, "t": true,
}

var supportGenericEnglish = map[string]bool{
	"error": true, "errors": true, "issue": true, "issues": true, "problem": true,
	"problems": true, "fix": true, "fixes": true, "fixed": true, "fixing": true,
	"solution": true, "solutions": true, "help": true, "support": true,
	"update": true, "updates": true, "updated": true, "change": true,
	"changes": true, "changed": true, "add": true, "added": true, "remove": true,
	"removed": true, "test": true, "tests": true, "testing": true, "code": true,
	"file": true, "files": true, "data": true, "info": true, "information": true,
	"note": true, "notes": true, "config": true, "configuration": true,
	"setting": true, "settings": true, "option": true, "options": true,
	"use": true, "using": true, "used": true, "work": true, "works": true,
	"working": true, "need": true, "needs": true, "want": true, "wants": true,
	"make": true, "makes": true, "made": true, "get": true, "gets": true,
	"got": true, "check": true, "checks": true, "please": true, "thanks": true,
	"thank": true, "hello": true, "hi": true, "system": true, "api": true,
}

// Split before forming bigrams so an ignored phrase cannot join two words.
var supportHanBoundary = regexp.MustCompile(`为什么|问题|错误|故障|异常|修复|解决|处理|检查|排查|配置|设置|修改|更新|添加|删除|方法|方式|说明|信息|数据|系统|文件|使用|需要|如何|怎么|什么|可以|一下|这个|那个|我们|你们|他们|帮忙|支持|测试|代码|[的是了在和与及或请我你他她它们这那有就都也很吗呢吧啊呀哦着被把让给对从到而且但又再还已将]`)

func addHanFeatures(rs []rune, out map[string]struct{}) {
	for _, part := range supportHanBoundary.Split(string(rs), -1) {
		seg := []rune(part)
		for i := 1; i < len(seg); i++ {
			out["zh:"+string(seg[i-1:i+1])] = struct{}{}
		}
	}
}

// A weak group needs lexical and factual evidence in the same section.
// For strong groups only an explicit quantity request can veto the lead.
func applySupportGate(diag *ExperimentDiagnostics, task, project string, bodies []string) {
	if len(bodies) == 0 {
		return
	}
	if diag.Decision == "retain" {
		if factNumQ.MatchString(task) && !factCompatible(task, bodies[0]) {
			diag.Decision = "reject"
			diag.Reason = "unsupported_fact"
		}
		return
	}
	q := supportQuery(task, project)
	for _, body := range bodies {
		if supportedBy(q, body) && factCompatible(task, body) {
			diag.Decision = "retain"
			diag.Reason = "single_section_support"
			return
		}
	}
}
