package eval

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode"
)

func hasHan(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func TestGateConfirmCorpusStructure(t *testing.T) {
	const (
		base = "testdata/gateconfirm"
		asOf = "2026-12-27T12:00:00+08:00"
	)
	var provenance struct {
		Schema              int
		Corpus, Owner       string
		Origin              string
		ContainsPrivateData bool   `json:"contains_private_data"`
		AsOf                string `json:"as_of"`
		Redaction           string
		Cases, Snapshot     string
		Categories          []string
		ProvenanceNotes     string `json:"provenance_notes"`
	}
	rawProv, err := os.ReadFile(filepath.Join(base, "provenance.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(rawProv, &provenance); err != nil {
		t.Fatal(err)
	}
	if provenance.Schema != 1 || provenance.Corpus == "" || provenance.Owner == "" ||
		!strings.Contains(provenance.Origin, "synthetic") || provenance.ContainsPrivateData ||
		provenance.Redaction != "synthetic" || provenance.Cases != "cases.jsonl" ||
		provenance.Snapshot != "snapshot" || provenance.AsOf != asOf || provenance.ProvenanceNotes == "" {
		t.Fatalf("invalid provenance: %+v", provenance)
	}
	now, err := time.Parse(time.RFC3339, provenance.AsOf)
	if err != nil || now.Format(time.RFC3339) != asOf || now.Location() == time.UTC {
		t.Fatalf("invalid fixed as-of: %q %v", provenance.AsOf, err)
	}

	data, err := os.ReadFile(filepath.Join(base, provenance.Cases))
	if err != nil {
		t.Fatal(err)
	}
	cases, ok := labels(data, nil)
	if !ok {
		t.Fatal("cases rejected by eval label validation")
	}
	if len(cases) != 24 {
		t.Fatalf("need 24 cases, got %d", len(cases))
	}

	snap, err := freeze(filepath.Join(base, provenance.Snapshot), now, cases)
	if err != nil {
		t.Fatal(err)
	}
	cases, ok = labels(data, snap.Bodies)
	if !ok {
		t.Fatal("cases failed source/evidence validation")
	}

	byID := map[string]Case{}
	byTopic := map[string]Case{}
	scenarios := map[string]int{}
	answerableLang := map[string]int{}
	noAnswerLang := map[string]int{}
	var answerable, noAnswer int
	for _, c := range cases {
		if _, exists := byID[c.ID]; exists {
			t.Fatalf("duplicate id %s", c.ID)
		}
		byID[c.ID] = c
		if _, exists := byTopic[c.Topic]; exists {
			t.Fatalf("duplicate topic %s", c.Topic)
		}
		byTopic[c.Topic] = c
		if c.Split != "holdout" {
			t.Fatalf("case %s is not holdout", c.ID)
		}
		if !strings.Contains(c.Reason, "gateconfirm synthetic") {
			t.Fatalf("case %s lacks synthetic provenance reason", c.ID)
		}
		scenarios[c.Scenario]++
		lang := "en"
		if hasHan(c.Query) {
			lang = "zh"
		}
		if c.Scenario == "no_answer" {
			noAnswer++
			noAnswerLang[lang]++
			if len(c.Accept) != 0 || len(c.Forbid) != 0 {
				t.Fatalf("no_answer case %s has labels", c.ID)
			}
		} else {
			answerable++
			answerableLang[lang]++
			if len(c.Accept) == 0 {
				t.Fatalf("answerable case %s lacks accept evidence", c.ID)
			}
		}
		prefix := "experience/holdout/" + c.Topic + "/"
		for _, a := range c.Accept {
			if !strings.HasPrefix(a.Ref, prefix) {
				t.Fatalf("case %s accept outside topic: %s", c.ID, a.Ref)
			}
		}
		for _, f := range c.Forbid {
			if !strings.HasPrefix(f, prefix) {
				t.Fatalf("case %s forbid outside topic: %s", c.ID, f)
			}
		}
		if c.Project != "" {
			if _, err := os.Stat(filepath.Join(base, provenance.Snapshot, "projects", c.Project+".md")); err != nil {
				t.Fatalf("case %s missing project profile %s: %v", c.ID, c.Project, err)
			}
		}
		dir := filepath.Join(base, provenance.Snapshot, "experience", "holdout", c.Topic)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("case %s topic %s has no source directory: %v", c.ID, c.Topic, err)
		}
		noteCount := 0
		for _, entry := range entries {
			if !entry.IsDir() && filepath.Ext(entry.Name()) == ".md" {
				noteCount++
			}
		}
		if noteCount < 1 || noteCount > 2 {
			t.Fatalf("topic %s has %d notes, want 1-2", c.Topic, noteCount)
		}
	}
	if len(byTopic) != 24 {
		t.Fatalf("need 24 distinct topics, got %d", len(byTopic))
	}
	if answerable != 16 || noAnswer != 8 {
		t.Fatalf("need 16 answerable and 8 no_answer, got %d/%d", answerable, noAnswer)
	}
	if answerableLang["en"] != 8 || answerableLang["zh"] != 8 {
		t.Fatalf("answerable EN/ZH not balanced: %v", answerableLang)
	}
	if noAnswerLang["en"] != 4 || noAnswerLang["zh"] != 4 {
		t.Fatalf("no_answer EN/ZH not balanced: %v", noAnswerLang)
	}
	for p := range snap.Files {
		if strings.HasPrefix(p, "experience/") && !strings.HasPrefix(p, "experience/holdout/") {
			t.Fatalf("source outside holdout namespace: %s", p)
		}
	}
	if scenarios["no_answer"] != 8 || scenarios["conflict"] == 0 || scenarios["cross_project"] == 0 ||
		scenarios["project"] == 0 || scenarios["identifier"] == 0 || scenarios["technical_identifier"] == 0 ||
		scenarios["chinese_task"] == 0 {
		t.Fatalf("unexpected scenario distribution: %v", scenarios)
	}
}
