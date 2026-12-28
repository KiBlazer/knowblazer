package recall

import (
	"strings"
	"unicode/utf8"

	"github.com/knowblazer/knowblazer/internal/textutil"
)

// Keep generic request language out of the evidence comparison.
var requestWords = textutil.TokenSet("the and or in for of on an is are as be this that with from when use using should must to it fix issue error test please need keep only not even current existing 修复 检查 任务 问题 错误 如何 需要 项目")

func evidenceTerms(text string) map[string]struct{} {
	terms := textutil.TokenSet(text)
	for t := range terms {
		if _, stop := requestWords[t]; stop || utf8.RuneCountInString(t) < 2 {
			delete(terms, t)
		}
	}
	return terms
}

// Resolve ties by abstaining. Size is checked after selection so an oversized
// winner cannot promote a weaker reference. Never expand outside ranked scope.
func selectEvidence(task string, tr *Trace) string {
	query := evidenceTerms(task)
	best, ref := 0, ""
	for _, id := range tr.Ranked {
		var body strings.Builder
		front := false
		for i, line := range strings.Split(tr.sections[id].body, "\n") {
			line = strings.TrimSpace(line)
			if i == 0 && line == "---" {
				front = true
				continue
			}
			if front {
				front = line != "---"
				continue
			}
			if strings.HasPrefix(line, "#") || strings.HasPrefix(strings.ToLower(line), "source:") {
				continue
			}
			body.WriteString(line)
			body.WriteByte('\n')
		}
		terms := evidenceTerms(body.String())
		hits := 0
		for term := range query {
			if _, ok := terms[term]; ok {
				hits++
			}
		}
		if hits > best {
			best, ref = hits, id
		} else if hits == best {
			ref = ""
		}
	}
	if best < 2 || (best < 4 && best*3 < len(query)) || len(tr.sections[ref].content) > 4096 {
		return ""
	}
	return ref
}
