package textutil

import (
	"sort"
	"strings"
	"unicode"
)

// IsCJK reports whether the rune is a CJK ideograph or phonetic character.
func IsCJK(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r)
}

// Tokenize extracts unique lowercase alphanumeric terms and CJK unigram/bigram tokens.
func Tokenize(text string) []string {
	counts, _ := TermFrequencies(text)
	out := make([]string, 0, len(counts))
	for term := range counts {
		out = append(out, term)
	}
	sort.Strings(out)
	return out
}

// TermFrequencies extracts term occurrences with their frequencies and total token count (for BM25).
func TermFrequencies(text string) (map[string]int, int) {
	text = strings.ToLower(text)
	counts := make(map[string]int)
	totalTokens := 0

	var latinBuf []rune
	var cjkBuf []rune

	flushLatin := func() {
		if len(latinBuf) >= 2 {
			word := string(latinBuf)
			counts[word]++
			totalTokens++
		}
		latinBuf = latinBuf[:0]
	}

	flushCJK := func() {
		n := len(cjkBuf)
		if n == 0 {
			return
		}
		totalTokens += n
		if n >= 2 {
			full := string(cjkBuf)
			counts[full]++
			for i := 0; i < n-1; i++ {
				bigram := string(cjkBuf[i : i+2])
				counts[bigram]++
			}
		}
		for i := 0; i < n; i++ {
			unigram := string(cjkBuf[i])
			counts[unigram]++
		}
		cjkBuf = cjkBuf[:0]
	}

	for _, r := range text {
		if IsCJK(r) {
			flushLatin()
			cjkBuf = append(cjkBuf, r)
		} else if unicode.IsLetter(r) || unicode.IsDigit(r) {
			flushCJK()
			latinBuf = append(latinBuf, r)
		} else {
			flushLatin()
			flushCJK()
		}
	}
	flushLatin()
	flushCJK()

	if totalTokens == 0 {
		totalTokens = 1
	}
	return counts, totalTokens
}

// TokenSet returns the unique tokens of text as a set, for similarity checks.
func TokenSet(text string) map[string]struct{} {
	set := make(map[string]struct{})
	for _, term := range Tokenize(text) {
		set[term] = struct{}{}
	}
	return set
}

// Jaccard returns the token overlap ratio of two sets (0 when either is empty).
func Jaccard(a, b map[string]struct{}) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for term := range a {
		if _, ok := b[term]; ok {
			inter++
		}
	}
	union := len(a) + len(b) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

// Summarize returns the first meaningful line of a memory body, without
// headings, list markers, or front matter, truncated to maxRunes. It is used
// to give memories a title that carries signal instead of a generic "Memory".
func Summarize(text string, maxRunes int) string {
	for _, raw := range strings.Split(stripFrontMatter(text), "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || line == "---" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "Source:") {
			continue
		}
		line = strings.TrimSpace(strings.TrimLeft(line, "-*+> \t"))
		line = strings.Trim(line, "*`_")
		if line == "" {
			continue
		}
		line = firstSentence(line)
		if runes := []rune(line); maxRunes > 0 && len(runes) > maxRunes {
			line = strings.TrimSpace(string(runes[:maxRunes])) + "…"
		}
		return line
	}
	return ""
}

func firstSentence(line string) string {
	for i, r := range line {
		switch r {
		case '。', '！', '？', '；', '!', '?', ';':
			return strings.TrimSpace(line[:i])
		case '.':
			if i+1 >= len(line) || line[i+1] == ' ' {
				return strings.TrimSpace(line[:i])
			}
		}
	}
	return strings.TrimSpace(line)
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

// IsGenericTitle reports whether a heading carries no topical signal (an
// imported memory titled "Memory" tells the reader nothing).
func IsGenericTitle(title string) bool {
	switch strings.ToLower(strings.TrimSpace(title)) {
	case "", "memory", "note", "untitled", "synthesized memory", "auto memory":
		return true
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(title)), "knowblazer-remember-")
}

// Slug builds a filename-safe slug, preserving unicode letters (e.g. CJK).
func Slug(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	var buf strings.Builder
	hyphen := false
	for _, r := range value {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			buf.WriteRune(r)
			hyphen = false
		} else if !hyphen {
			if buf.Len() > 0 {
				buf.WriteByte('-')
				hyphen = true
			}
		}
	}
	return strings.TrimSuffix(buf.String(), "-")
}
