package recall

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/knowblazer/knowblazer/internal/bm25"
	"github.com/knowblazer/knowblazer/internal/textutil"
)

// MatchConfig is an explicit, auditable P0-03 experimental matching configuration.
// It is never used unless passed through Options.Match or --match-config.
type MatchConfig struct {
	// Runtime policies are identified separately from the matching configuration.
	Corrections        bool            `json:"-"`
	SourceOrder        SourceOrder     `json:"-"`
	SectionGate        string          `json:"-"`
	SupportGate        bool            `json:"-"`
	BaselineGate       bool            `json:"-"`
	SuppressSuperseded bool            `json:"-"`
	Schema             int             `json:"schema"`
	Version            string          `json:"version"`
	Mechanisms         MatchMechanisms `json:"mechanisms"`
	Dictionary         ConceptDict     `json:"dictionary"`
}

type MatchMechanisms struct {
	Identifiers FeatureConfig `json:"identifiers"`
	Compound    FeatureConfig `json:"compound"`
	Concepts    ConceptConfig `json:"concepts"`
	Fields      FieldConfig   `json:"fields"`
}

type FeatureConfig struct {
	Enabled bool    `json:"enabled"`
	Weight  float64 `json:"weight"`
}

type ConceptConfig struct {
	Enabled       bool    `json:"enabled"`
	Weight        float64 `json:"weight"`
	MaxExpansions int     `json:"max_expansions"`
	NegationGuard bool    `json:"negation_guard"`
}

type FieldConfig struct {
	Enabled bool    `json:"enabled"`
	Path    float64 `json:"path"`
	Title   float64 `json:"title"`
	Body    float64 `json:"body"`
}

type ConceptDict struct {
	Version  string    `json:"version"`
	Concepts []Concept `json:"concepts"`
}

type Concept struct {
	ID      string   `json:"id"`
	Aliases []string `json:"aliases"`
}

// MatchDiagnostics is private per-query matching observation. It contains only
// counts and scores, never raw queries, fields, terms, paths or bodies.
type MatchDiagnostics struct {
	ConfigHash         string
	SectionRemoved     int `json:",omitempty"`
	SectionVetoed      int `json:",omitempty"`
	Corrected          int `json:",omitempty"`
	Suppressed         int `json:",omitempty"`
	Mechanisms         []string
	M1Query            int
	M1Matched          int
	M2Query            int
	M2Matched          int
	M3Query            int
	M3Matched          int
	M3Negated          int
	RawMaxAll          float64
	FinalMaxAll        float64
	RawAdmitted        int
	FinalAdmitted      int
	RawAtLeast28       int
	FinalAtLeast28     int
	SelectedBaseFirst  float64
	SelectedBaseMax    float64
	SelectedFinalFirst float64
	SelectedFinalMax   float64
}

// ParseMatchConfig strictly parses and validates a local match configuration.
func ParseMatchConfig(data []byte) (*MatchConfig, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var c MatchConfig
	if err := dec.Decode(&c); err != nil {
		return nil, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, errors.New("trailing match config content")
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func finiteNonNegative(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0
}

// Validate rejects malformed or ambiguous configurations instead of silently
// falling back to default matching.
func (c *MatchConfig) Validate() error {
	if c == nil {
		return errors.New("nil match config")
	}
	switch c.SectionGate {
	case "":
	case "strict", "hybrid", "guarded":
		if c.BaselineGate || c.SupportGate {
			return errors.New("section and group gates are mutually exclusive")
		}
	default:
		return errors.New("invalid section gate")
	}
	if c.SupportGate && !c.BaselineGate {
		return errors.New("support gate requires baseline gate")
	}
	if c.Corrections && (!c.SuppressSuperseded || c.SourceOrder != "") {
		return errors.New("corrections require original order and supersession")
	}
	if !c.SourceOrder.Valid() {
		return errors.New("invalid source order")
	}
	if c.Schema != 1 {
		return errors.New("unsupported match config schema")
	}
	if strings.TrimSpace(c.Version) == "" {
		return errors.New("match config version required")
	}
	m := &c.Mechanisms
	if !finiteNonNegative(m.Identifiers.Weight) || !finiteNonNegative(m.Compound.Weight) ||
		!finiteNonNegative(m.Concepts.Weight) || !finiteNonNegative(m.Fields.Path) ||
		!finiteNonNegative(m.Fields.Title) || !finiteNonNegative(m.Fields.Body) {
		return errors.New("negative or non-finite weight")
	}
	if !m.Identifiers.Enabled && !m.Compound.Enabled && !m.Concepts.Enabled && !m.Fields.Enabled {
		return errors.New("at least one mechanism must be enabled")
	}
	if m.Identifiers.Enabled && m.Identifiers.Weight <= 0 {
		return errors.New("identifiers weight must be positive")
	}
	if m.Compound.Enabled && m.Compound.Weight <= 0 {
		return errors.New("compound weight must be positive")
	}
	if m.Concepts.Enabled {
		if m.Concepts.Weight <= 0 {
			return errors.New("concepts weight must be positive")
		}
		if m.Concepts.MaxExpansions < 1 || m.Concepts.MaxExpansions > 32 {
			return errors.New("concepts max_expansions out of range")
		}
		if strings.TrimSpace(c.Dictionary.Version) == "" || len(c.Dictionary.Concepts) == 0 {
			return errors.New("concept dictionary required")
		}
		ids := map[string]bool{}
		for _, concept := range c.Dictionary.Concepts {
			if strings.TrimSpace(concept.ID) == "" || ids[strings.ToLower(strings.TrimSpace(concept.ID))] {
				return errors.New("invalid or duplicate concept id")
			}
			ids[strings.ToLower(strings.TrimSpace(concept.ID))] = true
			if len(concept.Aliases) == 0 {
				return errors.New("concept aliases required")
			}
			aliases := map[string]bool{}
			for _, alias := range concept.Aliases {
				a := strings.ToLower(strings.TrimSpace(alias))
				if a == "" || aliases[a] {
					return errors.New("empty or duplicate concept alias")
				}
				aliases[a] = true
			}
		}
	} else if m.Concepts.MaxExpansions < 0 {
		return errors.New("negative max_expansions")
	}
	if m.Fields.Enabled {
		if m.Fields.Path+m.Fields.Title+m.Fields.Body <= 0 {
			return errors.New("field weights must sum above zero")
		}
	}
	return nil
}

// Hash returns the canonical config/dictionary digest.
func (c *MatchConfig) Hash() string {
	b, _ := json.Marshal(c)
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// Algorithm returns the unique report Algorithm identifier for config + gate state.
func (c *MatchConfig) Algorithm(gateB28 bool) string {
	suffix := "off"
	if gateB28 {
		suffix = "B28"
	}
	if c.BaselineGate {
		suffix = "F1-B28-v1"
		if c.SupportGate {
			suffix += "-support-v3"
		}
	}
	if c.SectionGate != "" {
		suffix = "section-" + c.SectionGate + "-v1"
	}
	if c.SuppressSuperseded {
		suffix += "-supersession-v1"
	}
	if c.Corrections {
		return fmt.Sprintf("P0-05-scope-v1-%s-%s-correction-v1", c.Hash()[:16], suffix)
	}
	if c.SourceOrder != "" {
		return fmt.Sprintf("P0-04-scope-v1-%s-%s-%s-v1", c.Hash()[:16], suffix, c.SourceOrder)
	}
	return fmt.Sprintf("P0-03-scope-v1-%s-%s", c.Hash()[:16], suffix)
}

// MechanismsList returns enabled mechanism names in fixed order.
func (c *MatchConfig) MechanismsList() []string {
	var out []string
	if c.Mechanisms.Identifiers.Enabled {
		out = append(out, "M1")
	}
	if c.Mechanisms.Compound.Enabled {
		out = append(out, "M2")
	}
	if c.Mechanisms.Concepts.Enabled {
		out = append(out, "M3")
	}
	if c.Mechanisms.Fields.Enabled {
		out = append(out, "M4")
	}
	return out
}

type matchQuery struct {
	identifiers []string
	compounds   []string
	concepts    []matchConcept
}

type matchConcept struct {
	id      string
	aliases []string
}

type matchField struct {
	name   string
	text   string
	lower  string
	factor float64
	freqs  map[string]int
	length int
}

type matchPrepared struct {
	baseScore  float64
	finalScore float64
}

var (
	m1OptionLong  = regexp.MustCompile(`--[A-Za-z0-9][A-Za-z0-9_-]*`)
	m1Short       = regexp.MustCompile(`-[A-Za-z]`)
	m1Version     = regexp.MustCompile(`(?i)v?[0-9]+(?:\.[0-9]+)+`)
	m1PathToken   = regexp.MustCompile(`[A-Za-z0-9_./\\-]+`)
	m1Namespace   = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*(?:::[A-Za-z0-9_]+)+`)
	m1Ticket      = regexp.MustCompile(`[A-Z]{2,}-[0-9]+`)
	m2Token       = regexp.MustCompile(`[A-Za-z0-9_-]+`)
	m1FileExt     = regexp.MustCompile(`\.[A-Za-z][A-Za-z0-9]*$`)
	cjkNegPattern = regexp.MustCompile(`(?:不要|不用|无需|不需要|避免|禁止|没有|未|无|别|不)(?:使用|用|启用|采用|配置|设置)?$`)
	latinWord     = regexp.MustCompile(`[a-z']+`)
)

var latinNegations = map[string]bool{
	"no": true, "not": true, "without": true, "avoid": true,
	"never": true, "disable": true, "disabled": true, "cannot": true,
}

type byteSpan struct{ start, end int }

func overlaps(sp byteSpan, spans []byteSpan) bool {
	for _, s := range spans {
		if sp.start < s.end && sp.end > s.start {
			return true
		}
	}
	return false
}

func asciiWord(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '_'
}

func exactLeftOK(s string, start int) bool {
	if start == 0 {
		return true
	}
	p := s[start-1]
	if asciiWord(p) {
		return false
	}
	if (p == '.' || p == '-') && start >= 2 && asciiWord(s[start-2]) {
		return false
	}
	return true
}

func exactRightOK(s string, end int) bool {
	if end >= len(s) {
		return true
	}
	n := s[end]
	if asciiWord(n) {
		return false
	}
	if (n == '.' || n == '-' || n == '/') && end+1 < len(s) && asciiWord(s[end+1]) {
		return false
	}
	return true
}

func exactContainsLower(t, k string) bool {
	if k == "" {
		return false
	}
	for off := 0; off <= len(t)-len(k); {
		i := strings.Index(t[off:], k)
		if i < 0 {
			return false
		}
		start := off + i
		end := start + len(k)
		if exactLeftOK(t, start) && exactRightOK(t, end) {
			return true
		}
		off = start + 1
	}
	return false
}

func trimTokenSpan(raw string, start, end int) (int, int, string) {
	for start < end && (raw[start] == '.' || raw[start] == '/' || raw[start] == '\\' && start+1 < end) {
		if raw[start] == '.' && start+1 < end && raw[start+1] == '/' {
			start += 2
			continue
		}
		if raw[start] == '/' {
			// Keep absolute/relative path slashes; only trim a leading "./".
			break
		}
		break
	}
	for end > start && strings.ContainsRune(".,;:", rune(raw[end-1])) {
		end--
	}
	return start, end, strings.ToLower(raw[start:end])
}

func extractIdentifiers(raw string) ([]string, []byteSpan) {
	var keys []string
	seen := map[string]bool{}
	var spans []byteSpan
	add := func(start, end int, key string, span bool) {
		key = strings.ToLower(strings.TrimSpace(key))
		if len(key) < 2 {
			return
		}
		if span {
			spans = append(spans, byteSpan{start, end})
		}
		if !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	// Long options.
	for _, m := range m1OptionLong.FindAllStringIndex(raw, -1) {
		s, e := m[0], m[1]
		for e > s && raw[e-1] == '-' {
			e--
		}
		if s >= e || !exactLeftOK(raw, s) || !exactRightOK(raw, e) {
			continue
		}
		add(s, e, raw[s:e], true)
	}
	// Short options.
	for _, m := range m1Short.FindAllStringIndex(raw, -1) {
		s, e := m[0], m[1]
		if s > 0 && raw[s-1] == '-' {
			continue // long option or double dash
		}
		if !exactLeftOK(raw, s) || !exactRightOK(raw, e) {
			continue
		}
		add(s, e, raw[s:e], true)
	}
	// Versions.
	for _, m := range m1Version.FindAllStringIndex(raw, -1) {
		s, e := m[0], m[1]
		if !exactLeftOK(raw, s) || !exactRightOK(raw, e) {
			continue
		}
		add(s, e, raw[s:e], true)
	}
	// Namespaces.
	for _, m := range m1Namespace.FindAllStringIndex(raw, -1) {
		s, e := m[0], m[1]
		if !exactLeftOK(raw, s) || !exactRightOK(raw, e) {
			continue
		}
		add(s, e, raw[s:e], true)
	}
	// Tickets.
	for _, m := range m1Ticket.FindAllStringIndex(raw, -1) {
		s, e := m[0], m[1]
		add(s, e, raw[s:e], true)
	}
	// Paths/files with separators or dotted extensions.
	for _, m := range m1PathToken.FindAllStringIndex(raw, -1) {
		s, e, tok := trimTokenSpan(raw, m[0], m[1])
		if tok == "" || len(tok) < 2 || !isASCIIWordEdge(tok[0]) || !isASCIIWordEdge(tok[len(tok)-1]) {
			continue
		}
		isPath := strings.ContainsAny(tok, `/\`)
		isFile := strings.Contains(tok, ".") && m1FileExt.MatchString(tok)
		if !isPath && !isFile {
			continue
		}
		// Do not classify a version such as 1.2.3 as a file.
		if isFile && !isPath {
			base := tok
			if i := strings.LastIndex(base, "."); i > 0 {
				ext := base[i+1:]
				if len(ext) > 0 && unicode.IsDigit(rune(ext[0])) {
					continue
				}
			}
		}
		add(s, e, tok, true)
	}
	return keys, spans
}

func isASCIIWordEdge(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9'
}

func containsCJK(s string) bool {
	for _, r := range s {
		if textutil.IsCJK(r) {
			return true
		}
	}
	return false
}

func splitTokenComponents(raw string) ([]string, string) {
	var comps []string
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == '_' || r == '-'
	}) {
		rs := []rune(part)
		if len(rs) == 0 {
			continue
		}
		start := 0
		for i := 1; i < len(rs); i++ {
			prev, curr := rs[i-1], rs[i]
			nextLower := i+1 < len(rs) && unicode.IsLower(rs[i+1])
			boundary := false
			if unicode.IsLower(prev) && unicode.IsUpper(curr) {
				boundary = true
			} else if unicode.IsDigit(prev) != unicode.IsDigit(curr) && (unicode.IsLetter(prev) || unicode.IsDigit(prev)) && (unicode.IsLetter(curr) || unicode.IsDigit(curr)) {
				boundary = true
			} else if unicode.IsUpper(prev) && unicode.IsUpper(curr) && nextLower {
				boundary = true
			}
			if boundary {
				comps = append(comps, strings.ToLower(string(rs[start:i])))
				start = i
			}
		}
		comps = append(comps, strings.ToLower(string(rs[start:])))
	}
	var out []string
	var b strings.Builder
	for _, c := range comps {
		if c == "" {
			continue
		}
		out = append(out, c)
		b.WriteString(c)
	}
	return out, b.String()
}

func extractCompounds(raw string, idSpans []byteSpan) []string {
	var keys []string
	seen := map[string]bool{}
	for _, m := range m2Token.FindAllStringIndex(raw, -1) {
		sp := byteSpan{m[0], m[1]}
		if overlaps(sp, idSpans) {
			continue
		}
		comps, full := splitTokenComponents(raw[m[0]:m[1]])
		if len(comps) < 2 || len(full) < 4 {
			continue
		}
		if !seen[full] {
			seen[full] = true
			keys = append(keys, full)
		}
	}
	return keys
}

// Flattening camel-case components only strips separators and folds ASCII case.
func fieldForms(text string) map[string]bool {
	out := make(map[string]bool)
	var buf [64]byte
	b, in := buf[:0], false
	for i := 0; i < len(text); i++ {
		c := text[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' {
			in = true
			if c != '-' && c != '_' {
				if c >= 'A' && c <= 'Z' {
					c += 'a' - 'A'
				}
				b = append(b, c)
			}
		} else if in {
			if len(b) >= 4 {
				out[string(b)] = true
			}
			b, in = b[:0], false
		}
	}
	if len(b) >= 4 {
		out[string(b)] = true
	}
	return out
}

func aliasBoundaryOK(s string, start, end int) bool {
	if start > 0 && asciiWord(s[start-1]) {
		return false
	}
	if end < len(s) && asciiWord(s[end]) {
		return false
	}
	return true
}

func negatedBefore(text string, start int) bool {
	prefix := text[:start]
	// Keep only the current clause.
	cut := 0
	for i, r := range prefix {
		switch r {
		case ',', '，', '.', '。', ';', '；', '!', '！', '?', '？', '\n':
			cut = i + len(string(r))
		}
	}
	clause := strings.ToLower(strings.TrimSpace(prefix[cut:]))
	if clause == "" {
		return false
	}
	if cjkNegPattern.MatchString(clause) {
		return true
	}
	words := latinWord.FindAllString(clause, -1)
	if len(words) > 4 {
		words = words[len(words)-4:]
	}
	for _, w := range words {
		if latinNegations[w] {
			return true
		}
	}
	return false
}

func findAliasLower(t, a string, guard bool) (bool, int) {
	if a == "" {
		return false, 0
	}
	negated := 0
	if containsCJK(a) {
		for off := 0; off <= len(t)-len(a); {
			i := strings.Index(t[off:], a)
			if i < 0 {
				break
			}
			start := off + i
			if guard && negatedBefore(t, start) {
				negated++
				off = start + len(a)
				continue
			}
			return true, negated
		}
		return false, negated
	}
	for off := 0; off <= len(t)-len(a); {
		i := strings.Index(t[off:], a)
		if i < 0 {
			break
		}
		start := off + i
		end := start + len(a)
		if !aliasBoundaryOK(t, start, end) {
			off = start + 1
			continue
		}
		if guard && negatedBefore(t, start) {
			negated++
			off = start + len(a)
			continue
		}
		return true, negated
	}
	return false, negated
}

func sortedDictionary(dict ConceptDict) []matchConcept {
	type indexed struct {
		id      string
		aliases []string
	}
	var all []indexed
	for _, c := range dict.Concepts {
		aliases := make([]string, 0, len(c.Aliases))
		for _, a := range c.Aliases {
			aliases = append(aliases, strings.ToLower(strings.TrimSpace(a)))
		}
		all = append(all, indexed{strings.TrimSpace(c.ID), aliases})
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].id < all[j].id })
	out := make([]matchConcept, 0, len(all))
	for _, c := range all {
		out = append(out, matchConcept{id: c.id, aliases: c.aliases})
	}
	return out
}

func prepareMatchQuery(cfg *MatchConfig, task string, md *MatchDiagnostics) matchQuery {
	var q matchQuery
	if md != nil {
		md.ConfigHash = cfg.Hash()
		md.Mechanisms = cfg.MechanismsList()
	}
	if cfg.Mechanisms.Identifiers.Enabled {
		ids, idSpans := extractIdentifiers(task)
		q.identifiers = ids
		if md != nil {
			md.M1Query = len(ids)
		}
		if cfg.Mechanisms.Compound.Enabled {
			q.compounds = extractCompounds(task, idSpans)
			if md != nil {
				md.M2Query = len(q.compounds)
			}
		}
	} else if cfg.Mechanisms.Compound.Enabled {
		q.compounds = extractCompounds(task, nil)
		if md != nil {
			md.M2Query = len(q.compounds)
		}
	}
	if cfg.Mechanisms.Concepts.Enabled {
		var triggered []matchConcept
		negated := 0
		for _, concept := range sortedDictionary(cfg.Dictionary) {
			hit := false
			for _, alias := range concept.aliases {
				ok, neg := findAliasLower(strings.ToLower(task), alias, cfg.Mechanisms.Concepts.NegationGuard)
				negated += neg
				if ok {
					hit = true
					break
				}
			}
			if hit {
				triggered = append(triggered, concept)
			}
		}
		if len(triggered) > cfg.Mechanisms.Concepts.MaxExpansions {
			triggered = triggered[:cfg.Mechanisms.Concepts.MaxExpansions]
		}
		q.concepts = triggered
		if md != nil {
			md.M3Query = len(triggered)
			md.M3Negated = negated
		}
	}
	return q
}

func featureFieldFactor(cfg *MatchConfig, name string) float64 {
	if !cfg.Mechanisms.Fields.Enabled {
		return 1
	}
	w := cfg.Mechanisms.Fields.Body
	switch name {
	case "path":
		w = cfg.Mechanisms.Fields.Path
	case "title":
		w = cfg.Mechanisms.Fields.Title
	}
	maxW := math.Max(cfg.Mechanisms.Fields.Path, math.Max(cfg.Mechanisms.Fields.Title, cfg.Mechanisms.Fields.Body))
	if maxW <= 0 || w <= 0 {
		return 0
	}
	return w / maxW
}

func matchFields(cfg *MatchConfig, sec sectionItem) []matchField {
	var out []matchField
	if sec.path != "" {
		out = append(out, matchField{name: "path", text: sec.path, lower: strings.ToLower(sec.path), factor: featureFieldFactor(cfg, "path")})
	}
	if sec.title != "" {
		out = append(out, matchField{name: "title", text: sec.title, lower: strings.ToLower(sec.title), factor: featureFieldFactor(cfg, "title")})
	}
	if sec.body != "" {
		out = append(out, matchField{name: "body", text: sec.body, lower: strings.ToLower(sec.body), factor: featureFieldFactor(cfg, "body")})
	}
	return out
}

func bestFieldMatchLower(fields []matchField, fn func(lower string) bool) float64 {
	best := -1.0
	for _, f := range fields {
		if fn(f.lower) && f.factor > best {
			best = f.factor
		}
	}
	if best < 0 {
		return 0
	}
	return best
}

func fieldBM25Fields(cfg *MatchConfig, secs []sectionItem) ([][]matchField, []float64) {
	// Return per-section fields with token freqs/lengths and normalized BM25 weights.
	fields := make([][]matchField, len(secs))
	var sumPath, sumTitle, sumBody float64
	var nPath, nTitle, nBody int
	for i := range secs {
		fields[i] = matchFields(cfg, secs[i])
		for j := range fields[i] {
			f := &fields[i][j]
			fre, length := textutil.TermFrequencies(f.text)
			f.freqs, f.length = fre, length
			switch f.name {
			case "path":
				sumPath += float64(length)
				nPath++
			case "title":
				sumTitle += float64(length)
				nTitle++
			case "body":
				sumBody += float64(length)
				nBody++
			}
		}
	}
	avg := []float64{1, 1, 1}
	if nPath > 0 && sumPath > 0 {
		avg[0] = sumPath / float64(nPath)
	}
	if nTitle > 0 && sumTitle > 0 {
		avg[1] = sumTitle / float64(nTitle)
	}
	if nBody > 0 && sumBody > 0 {
		avg[2] = sumBody / float64(nBody)
	}
	return fields, avg
}

func fieldContribution(corpus *bm25.Corpus, avgLen float64, f matchField, keywords []string) float64 {
	if f.length == 0 || len(f.freqs) == 0 {
		return 0
	}
	fc := bm25.Corpus{TotalDocs: corpus.TotalDocs, AvgDocLen: avgLen, DocFreq: corpus.DocFreq, K1: corpus.K1, B: corpus.B}
	return fc.Score(bm25.Document{Length: f.length, Freqs: f.freqs}, keywords)
}

func conceptDocFreq(n float64, df int) float64 {
	d := float64(df)
	if n <= 0 {
		return 0
	}
	return math.Log(1.0 + (n-d+0.5)/(d+0.5))
}

func scoreMatchSections(cfg *MatchConfig, q matchQuery, keywords []string, secs []sectionItem, corpus *bm25.Corpus, minScore float64, md *MatchDiagnostics) []matchPrepared {
	out := make([]matchPrepared, len(secs))
	fieldsBySec := make([][]matchField, len(secs))
	var avg []float64
	if cfg.Mechanisms.Fields.Enabled {
		fieldsBySec, avg = fieldBM25Fields(cfg, secs)
	} else {
		for i := range secs {
			fieldsBySec[i] = matchFields(cfg, secs[i])
		}
	}
	// Precompute query feature doc presence and concept df.
	sectionForms := make([][]map[string]bool, len(secs))
	var conceptPresent [][]bool
	if len(q.compounds) > 0 {
		for i := range secs {
			sectionForms[i] = make([]map[string]bool, len(fieldsBySec[i]))
			for j, f := range fieldsBySec[i] {
				sectionForms[i][j] = fieldForms(f.text)
			}
		}
	}
	if cfg.Mechanisms.Concepts.Enabled && len(q.concepts) > 0 {
		conceptPresent = make([][]bool, len(secs))
		for i := range secs {
			conceptPresent[i] = make([]bool, len(q.concepts))
		}
	}
	conceptDF := make([]int, len(q.concepts))
	conceptMatchedFactors := make([][]float64, len(secs))
	if len(q.concepts) > 0 {
		for i := range secs {
			conceptMatchedFactors[i] = make([]float64, len(q.concepts))
			for ci, c := range q.concepts {
				best := -1.0
				for _, f := range fieldsBySec[i] {
					for _, alias := range c.aliases {
						ok, _ := findAliasLower(f.lower, alias, cfg.Mechanisms.Concepts.NegationGuard)
						if ok {
							if f.factor > best {
								best = f.factor
							}
							break
						}
					}
				}
				if best >= 0 {
					conceptPresent[i][ci] = true
					conceptMatchedFactors[i][ci] = best
					conceptDF[ci]++
				}
			}
		}
	}
	nDocs := float64(corpus.TotalDocs)
	conceptIDF := make([]float64, len(q.concepts))
	var totalIDF float64
	for ci := range q.concepts {
		conceptIDF[ci] = conceptDocFreq(nDocs, conceptDF[ci])
		totalIDF += conceptIDF[ci]
	}
	if totalIDF <= 0 && len(q.concepts) > 0 {
		for ci := range q.concepts {
			conceptIDF[ci] = 1
		}
		totalIDF = float64(len(q.concepts))
	}
	// M4 normalized weights.
	var normPath, normTitle, normBody float64
	if cfg.Mechanisms.Fields.Enabled {
		sum := cfg.Mechanisms.Fields.Path + cfg.Mechanisms.Fields.Title + cfg.Mechanisms.Fields.Body
		normPath = cfg.Mechanisms.Fields.Path / sum
		normTitle = cfg.Mechanisms.Fields.Title / sum
		normBody = cfg.Mechanisms.Fields.Body / sum
	}
	for i := range secs {
		base := corpus.Score(secs[i].bmDoc, keywords)
		score := base
		if cfg.Mechanisms.Fields.Enabled {
			hasPath := secs[i].path != ""
			hasTitle := secs[i].title != ""
			hasBody := secs[i].body != ""
			wp, wt, wb := normPath, normTitle, normBody
			if !hasTitle {
				wb += wt
				wt = 0
			}
			if !hasBody {
				if hasTitle {
					wt += wb
				} else {
					wp += wb
				}
				wb = 0
			}
			if !hasPath {
				if hasTitle {
					wt += wp
				} else {
					wb += wp
				}
				wp = 0
			}
			fieldScore := 0.0
			for _, f := range fieldsBySec[i] {
				switch f.name {
				case "path":
					fieldScore += wp * fieldContribution(corpus, avg[0], f, keywords)
				case "title":
					if hasTitle {
						fieldScore += wt * fieldContribution(corpus, avg[1], f, keywords)
					}
				case "body":
					if hasBody {
						fieldScore += wb * fieldContribution(corpus, avg[2], f, keywords)
					}
				}
			}
			score = fieldScore
		}
		if md != nil {
			if base > md.RawMaxAll {
				md.RawMaxAll = base
			}
			if base >= minScore {
				md.RawAdmitted++
			}
			if base >= 28 {
				md.RawAtLeast28++
			}
		}
		// M1
		if cfg.Mechanisms.Identifiers.Enabled && len(q.identifiers) > 0 {
			matched := 0
			sumFactor := 0.0
			for _, id := range q.identifiers {
				fac := bestFieldMatchLower(fieldsBySec[i], func(lower string) bool { return exactContainsLower(lower, id) })
				if fac > 0 {
					matched++
					sumFactor += fac
				}
			}
			if matched > 0 {
				score += cfg.Mechanisms.Identifiers.Weight * sumFactor / float64(len(q.identifiers))
			}
			if md != nil && matched > md.M1Matched {
				md.M1Matched = matched
			}
		}
		// M2
		if cfg.Mechanisms.Compound.Enabled && len(q.compounds) > 0 && len(sectionForms[i]) > 0 {
			matched := 0
			sumFactor := 0.0
			for _, form := range q.compounds {
				best := -1.0
				for j, f := range fieldsBySec[i] {
					if sectionForms[i][j][form] && f.factor > best {
						best = f.factor
					}
				}
				if best > 0 {
					matched++
					sumFactor += best
				}
			}
			if matched > 0 {
				score += cfg.Mechanisms.Compound.Weight * sumFactor / float64(len(q.compounds))
			}
			if md != nil && matched > md.M2Matched {
				md.M2Matched = matched
			}
		}
		// M3
		if cfg.Mechanisms.Concepts.Enabled && len(q.concepts) > 0 {
			matched := 0
			matchedWeight := 0.0
			for ci := range q.concepts {
				if conceptPresent[i][ci] {
					matched++
					matchedWeight += conceptIDF[ci] * conceptMatchedFactors[i][ci]
				}
			}
			if matched > 0 {
				score += cfg.Mechanisms.Concepts.Weight * matchedWeight / totalIDF
			}
			if md != nil && matched > md.M3Matched {
				md.M3Matched = matched
			}
		}
		out[i] = matchPrepared{baseScore: base, finalScore: score}
		if md != nil {
			if score > md.FinalMaxAll {
				md.FinalMaxAll = score
			}
			if score >= minScore {
				md.FinalAdmitted++
			}
			if score >= 28 {
				md.FinalAtLeast28++
			}
		}
	}
	return out
}
