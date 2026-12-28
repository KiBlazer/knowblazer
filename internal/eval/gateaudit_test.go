package eval

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"
)

const gateAuditAsOf = "2026-12-27T12:00:00+08:00"

type gateAuditProvenance struct {
	Schema              int
	Corpus, Owner       string
	Origin              string
	ContainsPrivateData bool     `json:"contains_private_data"`
	IndependentOf       []string `json:"independent_of"`
	AsOf                string   `json:"as_of"`
	Redaction           string
	Cases, Snapshot     string
	Categories          []string
	SplitPolicy         struct {
		AllHoldout    bool     `json:"all_holdout"`
		IsolateBy     []string `json:"isolate_by"`
		SourceLayout  string   `json:"source_layout"`
		NotesPerTopic string   `json:"notes_per_topic"`
		Tuning        string
	} `json:"split_policy"`
	Summary struct {
		Topics             int
		Cases              int
		Answerable         int
		AnswerableLanguage map[string]int `json:"answerable_language"`
		AnswerableFactType map[string]int `json:"answerable_fact_type"`
		NoAnswer           int            `json:"no_answer"`
		NoAnswerLanguage   map[string]int `json:"no_answer_language"`
	} `json:"summary"`
	TopicMetadata map[string]struct {
		Language   string
		FactType   string `json:"fact_type"`
		Answerable bool
		Scenario   string
	} `json:"topic_metadata"`
	ProvenanceNotes string `json:"provenance_notes"`
}

func isQuestion(q string) bool {
	return strings.HasSuffix(q, "?") || strings.HasSuffix(q, "？")
}

func gateAuditOverlap(query, note string) int {
	note = strings.ToLower(note)
	stop := map[string]bool{
		"what's": true, "what": true, "which": true, "where": true, "when": true,
		"how": true, "does": true, "do": true, "the": true, "is": true, "its": true,
		"for": true, "many": true, "stay": true, "in": true, "to": true, "of": true,
		"a": true, "an": true, "on": true, "with": true, "at": true, "are": true,
		"can": true, "should": true, "default": true, "use": true,
	}
	seen := map[string]bool{}
	fields := strings.FieldsFunc(strings.ToLower(query), func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-')
	})
	for _, f := range fields {
		f = strings.Trim(f, "-_")
		if len(f) >= 3 && !stop[f] && !hasHan(f) && strings.Contains(note, f) {
			seen[f] = true
		}
	}
	var hanRunes []rune
	flushHan := func() {
		for i := 0; i+1 < len(hanRunes); i++ {
			bg := string(hanRunes[i : i+2])
			if strings.Contains(note, bg) {
				seen[bg] = true
			}
		}
		hanRunes = hanRunes[:0]
	}
	for _, r := range query {
		if unicode.Is(unicode.Han, r) {
			hanRunes = append(hanRunes, r)
		} else {
			flushHan()
		}
	}
	flushHan()
	return len(seen)
}

func readGateAuditNoteBodies(root, snapshot string) (map[string]string, map[string][]string, error) {
	bodies := map[string]string{}
	byTopic := map[string][]string{}
	exp := filepath.Join(root, snapshot, "experience")
	err := filepath.WalkDir(exp, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if filepath.Ext(p) != ".md" {
			return fmt.Errorf("unexpected source file: %s", p)
		}
		rel, err := filepath.Rel(filepath.Join(root, snapshot), p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		parts := strings.Split(rel, "/")
		if len(parts) != 4 || parts[0] != "experience" || parts[1] != "holdout" {
			return fmt.Errorf("source outside holdout topic layout: %s", rel)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if !utf8.Valid(b) || strings.TrimSpace(string(b)) == "" {
			return fmt.Errorf("invalid note body: %s", rel)
		}
		if strings.HasPrefix(string(b), "#") || strings.Contains(string(b), "\n#") {
			return fmt.Errorf("note must be a single section: %s", rel)
		}
		bodies[rel+"#s1"] = string(b)
		byTopic[parts[2]] = append(byTopic[parts[2]], rel)
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	for topic := range byTopic {
		sort.Strings(byTopic[topic])
	}
	return bodies, byTopic, nil
}

func validateGateAudit(root string) error {
	var prov gateAuditProvenance
	rawProv, err := os.ReadFile(filepath.Join(root, "provenance.json"))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(rawProv, &prov); err != nil {
		return err
	}
	if prov.Schema != 1 || prov.Corpus == "" || prov.Owner == "" ||
		!strings.Contains(strings.ToLower(prov.Origin), "synthetic") ||
		!strings.Contains(strings.ToLower(prov.Origin), "independent") ||
		prov.ContainsPrivateData || prov.Redaction != "synthetic" ||
		prov.Cases != "cases.jsonl" || prov.Snapshot != "snapshot" ||
		prov.AsOf != gateAuditAsOf || prov.ProvenanceNotes == "" ||
		!prov.SplitPolicy.AllHoldout || prov.SplitPolicy.NotesPerTopic != "1-2" ||
		strings.Contains(strings.ToLower(prov.SplitPolicy.Tuning), "eval run") == false {
		return fmt.Errorf("invalid provenance contract: %+v", prov)
	}
	now, err := time.Parse(time.RFC3339, prov.AsOf)
	if err != nil || now.Format(time.RFC3339) != gateAuditAsOf {
		return fmt.Errorf("invalid as-of: %q %v", prov.AsOf, err)
	}
	if _, off := now.Zone(); off != 8*3600 {
		return fmt.Errorf("as-of offset must be +08:00")
	}
	wantCategories := []string{"identifier", "chinese_task", "project", "no_answer"}
	if !sameStrings(prov.Categories, wantCategories) {
		return fmt.Errorf("categories mismatch: %v", prov.Categories)
	}

	data, err := os.ReadFile(filepath.Join(root, prov.Cases))
	if err != nil {
		return err
	}
	rawCases, ok := labels(data, nil)
	if !ok {
		return fmt.Errorf("cases rejected by eval label schema")
	}
	bodies, byTopic, err := readGateAuditNoteBodies(root, prov.Snapshot)
	if err != nil {
		return err
	}
	cases, ok := labels(data, bodies)
	if !ok {
		return fmt.Errorf("cases failed exact evidence validation")
	}
	if len(cases) != 24 || len(rawCases) != 24 {
		return fmt.Errorf("need 24 cases, got %d", len(cases))
	}
	if len(byTopic) != 24 || len(prov.TopicMetadata) != 24 {
		return fmt.Errorf("need 24 topics, got sources=%d metadata=%d", len(byTopic), len(prov.TopicMetadata))
	}

	byID := map[string]bool{}
	seenTopics := map[string]bool{}
	langCount := map[string]int{}
	factCount := map[string]int{}
	answerable, noAnswer := 0, 0
	for _, c := range cases {
		if byID[c.ID] {
			return fmt.Errorf("duplicate id: %s", c.ID)
		}
		byID[c.ID] = true
		if c.Split != "holdout" {
			return fmt.Errorf("case %s is not holdout", c.ID)
		}
		if seenTopics[c.Topic] {
			return fmt.Errorf("duplicate topic: %s", c.Topic)
		}
		seenTopics[c.Topic] = true
		if !strings.Contains(c.Reason, "GateAudit synthetic") {
			return fmt.Errorf("case %s lacks synthetic reason", c.ID)
		}
		notes := byTopic[c.Topic]
		if len(notes) < 1 || len(notes) > 2 {
			return fmt.Errorf("topic %s needs 1-2 notes, got %d", c.Topic, len(notes))
		}
		meta, ok := prov.TopicMetadata[c.Topic]
		if !ok || meta.Scenario != c.Scenario || meta.Answerable != (c.Scenario != "no_answer") {
			return fmt.Errorf("topic metadata mismatch for %s", c.Topic)
		}
		lang := "en"
		if hasHan(c.Query) {
			lang = "zh"
		}
		if meta.Language != lang {
			return fmt.Errorf("language metadata mismatch for %s: %s vs %s", c.Topic, meta.Language, lang)
		}
		if utf8.RuneCountInString(c.Query) > 60 || !isQuestion(c.Query) {
			return fmt.Errorf("query for %s must be short and conversational: %q", c.ID, c.Query)
		}
		prefix := "experience/holdout/" + c.Topic + "/"
		for _, a := range c.Accept {
			if !strings.HasPrefix(a.Ref, prefix) {
				return fmt.Errorf("case %s accept outside topic: %s", c.ID, a.Ref)
			}
		}
		for _, f := range c.Forbid {
			if !strings.HasPrefix(f, prefix) {
				return fmt.Errorf("case %s forbid outside topic: %s", c.ID, f)
			}
		}
		if c.Scenario == "project" {
			if c.Project == "" {
				return fmt.Errorf("project case %s lacks project", c.ID)
			}
			if _, err := os.Stat(filepath.Join(root, prov.Snapshot, "projects", c.Project+".md")); err != nil {
				return fmt.Errorf("project case %s missing profile: %v", c.ID, err)
			}
		} else if c.Project != "" {
			return fmt.Errorf("non-project case %s has project", c.ID)
		}
		if c.Scenario == "no_answer" {
			noAnswer++
			if len(c.Accept) != 0 || len(c.Forbid) != 0 {
				return fmt.Errorf("no_answer %s must not label accept/forbid", c.ID)
			}
			var noteText string
			for _, ref := range notes {
				noteText += " " + bodies[ref+"#s1"]
			}
			if gateAuditOverlap(c.Query, noteText) < 2 {
				return fmt.Errorf("no_answer %s lacks strong lexical overlap", c.ID)
			}
			langCount["na-"+lang]++
			factCount["missing"]++
		} else {
			answerable++
			if len(c.Accept) == 0 {
				return fmt.Errorf("answerable %s lacks accept", c.ID)
			}
			langCount[lang]++
			if meta.FactType != "identifier" && meta.FactType != "path" && meta.FactType != "project" {
				return fmt.Errorf("invalid fact type for %s: %s", c.Topic, meta.FactType)
			}
			factCount[meta.FactType]++
		}
	}
	if answerable != 16 || noAnswer != 8 {
		return fmt.Errorf("need 16 answerable and 8 no_answer, got %d/%d", answerable, noAnswer)
	}
	if langCount["en"] != 8 || langCount["zh"] != 8 || langCount["na-en"] != 4 || langCount["na-zh"] != 4 {
		return fmt.Errorf("language balance mismatch: %v", langCount)
	}
	if factCount["identifier"] != 6 || factCount["path"] != 4 || factCount["project"] != 6 || factCount["missing"] != 8 {
		return fmt.Errorf("fact type balance mismatch: %v", factCount)
	}
	wantSummary := prov.Summary
	if wantSummary.Topics != 24 || wantSummary.Cases != 24 || wantSummary.Answerable != 16 || wantSummary.NoAnswer != 8 ||
		!sameIntMap(wantSummary.AnswerableLanguage, map[string]int{"en": 8, "zh": 8}) ||
		!sameIntMap(wantSummary.AnswerableFactType, map[string]int{"identifier": 6, "path": 4, "project": 6}) ||
		!sameIntMap(wantSummary.NoAnswerLanguage, map[string]int{"en": 4, "zh": 4}) {
		return fmt.Errorf("provenance summary mismatch: %+v", wantSummary)
	}
	return nil
}

func sameIntMap(a, b map[string]int) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func TestGateAuditCorpusStructure(t *testing.T) {
	root := "testdata/gateaudit"
	if err := validateGateAudit(root); err != nil {
		t.Fatal(err)
	}

	// Independence from the legacy and P1 fixtures: no reused ids, topics, or queries.
	data, err := os.ReadFile(filepath.Join(root, "cases.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	current, ok := labels(data, nil)
	if !ok {
		t.Fatal("current cases invalid")
	}
	oldIDs, oldTopics, oldQueries := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, rel := range []string{"testdata/cases.jsonl", "testdata/p1/cases.jsonl"} {
		b, err := os.ReadFile(rel)
		if err != nil {
			t.Fatal(err)
		}
		old, ok := labels(b, nil)
		if !ok {
			t.Fatalf("previous fixture invalid: %s", rel)
		}
		for _, c := range old {
			oldIDs[c.ID] = true
			oldTopics[c.Topic] = true
			oldQueries[strings.TrimSpace(c.Query)] = true
		}
	}
	for _, c := range current {
		if oldIDs[c.ID] || oldTopics[c.Topic] || oldQueries[strings.TrimSpace(c.Query)] {
			t.Fatalf("case %s reuses previous fixture vocabulary", c.ID)
		}
	}
}

func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0700)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0600)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestGateAuditRejectsSyntheticTempMutations(t *testing.T) {
	base := "testdata/gateaudit"
	cases := []struct {
		name   string
		mutate func(t *testing.T, root string)
	}{
		{"wrong as-of", func(t *testing.T, root string) {
			p := filepath.Join(root, "provenance.json")
			b, _ := os.ReadFile(p)
			b = []byte(strings.Replace(string(b), gateAuditAsOf, "2026-12-26T12:00:00+08:00", 1))
			if err := os.WriteFile(p, b, 0600); err != nil {
				t.Fatal(err)
			}
		}},
		{"inexact evidence", func(t *testing.T, root string) {
			p := filepath.Join(root, "cases.jsonl")
			b, _ := os.ReadFile(p)
			b = []byte(strings.Replace(string(b), "QUEUE_LEASE_SECONDS", "MISSING_EVIDENCE", 1))
			if err := os.WriteFile(p, b, 0600); err != nil {
				t.Fatal(err)
			}
		}},
		{"third note", func(t *testing.T, root string) {
			dir := filepath.Join(root, "snapshot", "experience", "holdout", "holdout-en-id-queue-lease")
			if err := os.WriteFile(filepath.Join(dir, "extra.md"), []byte("extra synthetic note\n"), 0600); err != nil {
				t.Fatal(err)
			}
		}},
		{"dev split case", func(t *testing.T, root string) {
			p := filepath.Join(root, "cases.jsonl")
			b, _ := os.ReadFile(p)
			b = []byte(strings.Replace(string(b), `"split":"holdout"`, `"split":"dev"`, 1))
			if err := os.WriteFile(p, b, 0600); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tmp := filepath.Join(t.TempDir(), "gateaudit")
			copyTree(t, base, tmp)
			tc.mutate(t, tmp)
			if err := validateGateAudit(tmp); err == nil {
				t.Fatal("mutated synthetic corpus was accepted")
			}
		})
	}
}
