package recall

import (
	"regexp"
	"strings"
)

var (
	factNumQ    = regexp.MustCompile(`(?i)\bhow\s+(many|much|long|far|old|tall|large|big|often|fast|high|deep|wide)\b|\bwhat\s+(is|was|are|were)\s+the\s+(number|count|total|amount|percent(age)?|size|length|height|width|distance|duration|price|cost)\b|\b(number|count|total|amount)\s+of\b|多少|几(个|项|种|次|位|条|岁|年|天|小时|分钟)|多久|多远|多长|多大|多高|多宽|多深|多重`)
	factVerQ    = regexp.MustCompile(`(?i)\b(version|ver\.?|revision)\b|版本|版号|第几版|哪(个|一)版|什么版`)
	factURLQ    = regexp.MustCompile(`(?i)\b(url|uri|link|website|web\s+site|web\s*page|homepage)\b|网址|链接|网页|网站|主页|域名`)
	factAbsent  = regexp.MustCompile(`(?i)\b(not|isn't|is\s+not|are\s+not|aren't|was\s+not|wasn't|were\s+not|weren't|does\s+not|doesn't|do\s+not|don't|did\s+not|didn't|cannot|can't|unable\s+to)\b[^.!?;。！？；\n]{0,35}\b(mention|say|specify|state|document|describe|provide|give|include|contain|show|record|report|confirm|determine|find|know)[a-z]{0,3}\b|\b(no|without)\b[^.!?;。！？；\n]{0,20}\b(information|data|details?|mention|record|documentation|answer)\b|\b(unknown|unclear|undocumented|unspecified|unavailable|n/a)\b|未(提及|提到|说明|记录|记载|提供|包含|给出|明确|公布|披露)|没有(提及|提到|说明|记录|记载|提供|包含|相关信息|信息|数据)|无法(确定|判断|得知|找到)|不详|未知|不清楚|缺乏(信息|记录|资料)`)
	factVersion = regexp.MustCompile(`(?i)\bv?\d+\.\d+(\.\d+)*\b|\bv\d+\b|\b(version|ver\.?|release|build|revision)\s*[:#-]?\s*v?\d+(\.\d+)*[A-Za-z0-9._-]*|(版本|版号)\s*[:：#号是为]*\s*v?\d`)
	factURL     = regexp.MustCompile(`(?i)https?://\S+|ftp://\S+|www\.\S+|\b[A-Za-z0-9-]+\.(com|org|net|io|dev|gov|edu|cn|app|ai)([/?#]\S*|\b)`)
	factNumber  = regexp.MustCompile(`\d|[零一二两三四五六七八九十百千万亿]+(个|项|种|次|位|条|岁|年|天|小时|分钟|秒|元|块|米|公里|千克|克|%|％)`)
	factSent    = regexp.MustCompile(`[.!?;。！？；\n]+`)
	factWord    = regexp.MustCompile(`[a-z]{2,}`)
	factHan     = regexp.MustCompile(`\p{Han}+`)
)

var factStop = map[string]bool{
	"how": true, "many": true, "much": true, "long": true, "far": true, "old": true, "tall": true, "large": true, "big": true, "often": true, "fast": true, "high": true, "deep": true, "wide": true, "what": true, "which": true, "who": true, "where": true, "when": true, "why": true, "is": true, "are": true, "was": true, "were": true, "the": true, "an": true, "of": true, "in": true, "on": true, "to": true, "for": true, "from": true, "by": true, "with": true, "and": true, "or": true, "do": true, "does": true, "did": true, "can": true, "could": true, "should": true, "would": true, "has": true, "have": true, "had": true, "it": true, "its": true, "this": true, "that": true, "these": true, "those": true, "there": true, "their": true, "they": true, "you": true, "your": true, "we": true, "our": true, "about": true, "as": true, "at": true, "if": true, "not": true, "please": true, "tell": true, "give": true, "show": true, "version": true, "release": true, "build": true, "revision": true, "url": true, "uri": true, "link": true, "website": true, "web": true, "site": true, "page": true, "homepage": true, "domain": true,
}

var factZHQuery = strings.NewReplacer("多少", " ", "几个", " ", "几项", " ", "几种", " ", "几次", " ", "几位", " ", "几条", " ", "多久", " ", "多远", " ", "多长", " ", "多大", " ", "多高", " ", "多宽", " ", "多深", " ", "多重", " ", "数量", " ", "总数", " ", "占比", " ", "百分比", " ", "请问", " ", "什么", " ", "哪个", " ", "哪些", " ", "如何", " ", "怎么", " ", "是否", " ", "版本", " ", "版号", " ", "网址", " ", "链接", " ", "网页", " ", "网站", " ", "主页", " ", "域名", " ", "这个", " ", "那个", " ", "的", " ", "是", " ", "有", " ", "在", " ", "吗", " ", "呢", " ")

func factKeywords(q string) []string {
	low := strings.ToLower(q)
	var out []string
	for _, w := range factWord.FindAllString(low, -1) {
		if !factStop[w] {
			out = append(out, factStem(w))
		}
	}
	for _, run := range factHan.FindAllString(factZHQuery.Replace(low), -1) {
		rs := []rune(run)
		for i := 0; i+1 < len(rs); i++ {
			out = append(out, string(rs[i:i+2]))
		}
	}
	return out
}

func factStem(w string) string {
	for _, s := range []string{"ing", "ed", "es", "s"} {
		if len(w) > len(s)+2 && strings.HasSuffix(w, s) {
			return strings.TrimSuffix(w, s)
		}
	}
	return w
}

func factHas(s string, kws []string) bool {
	for _, k := range kws {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}
func factNumNear(sent string, kws []string) bool {
	if len(kws) == 0 {
		return factNumber.MatchString(sent)
	}
	locs := factNumber.FindAllStringIndex(sent, -1)
	for _, k := range kws {
		ki := strings.Index(sent, k)
		if ki < 0 {
			continue
		}
		for _, loc := range locs {
			if loc[0] >= ki-64 && loc[0] <= ki+64 {
				return true
			}
		}
	}
	return false
}

// factCompatible conservatively rejects clear answer-shape mismatches; otherwise true.
func factCompatible(query, body string) bool {
	if strings.TrimSpace(query) == "" {
		return true
	}
	bodyLow, kws := strings.ToLower(body), factKeywords(query)
	sents, hasKW := factSent.Split(body, -1), factHas(bodyLow, kws)
	for _, s := range sents {
		sl := strings.ToLower(s)
		if factAbsent.MatchString(sl) && (len(kws) == 0 || factHas(sl, kws)) {
			return false
		}
	}
	if factAbsent.MatchString(body) && len(kws) > 0 && !hasKW {
		return false
	}
	if factNumQ.MatchString(query) {
		ok := len(kws) == 0 && factNumber.MatchString(body)
		for _, s := range sents {
			if !ok && factNumNear(strings.ToLower(s), kws) {
				ok = true
			}
		}
		if !ok {
			return false
		}
	}
	if factVerQ.MatchString(query) && !factVersion.MatchString(body) {
		return false
	}
	if factURLQ.MatchString(query) && !factURL.MatchString(body) {
		return false
	}
	return true
}
