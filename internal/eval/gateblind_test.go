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

func TestGateblindCorpusStructure(t *testing.T) {
	const (
		base  = "testdata/gateblind"
		asOf  = "2026-12-27T12:00:00+08:00"
		split = "snapshot"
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
		Answerable          int    `json:"answerable"`
		NoAnswer            int    `json:"no_answer"`
		ProvenanceNotes     string `json:"provenance_notes"`
	}
	rawProv, err := os.ReadFile(filepath.Join(base, "provenance.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(rawProv, &provenance); err != nil {
		t.Fatal(err)
	}
	if provenance.Schema != 1 || provenance.Corpus == "" || provenance.Owner != "P1-blind" ||
		!strings.Contains(provenance.Origin, "synthetic") || provenance.ContainsPrivateData ||
		provenance.Redaction != "synthetic" || provenance.Cases != "cases.jsonl" ||
		provenance.Snapshot != split || provenance.AsOf != asOf || provenance.ProvenanceNotes == "" {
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
		t.Fatalf("need exactly 24 cases, got %d", len(cases))
	}

	seenID := map[string]bool{}
	seenTopic := map[string]bool{}
	scenarioCount := map[string]int{}
	answerable, noAnswer := 0, 0
	answerableLanguage := map[string]int{}
	for _, c := range cases {
		if seenID[c.ID] || seenTopic[c.Topic] {
			t.Fatalf("duplicate id or topic: %s / %s", c.ID, c.Topic)
		}
		seenID[c.ID], seenTopic[c.Topic] = true, true
		if c.Split != "holdout" {
			t.Fatalf("case %s is not holdout: %s", c.ID, c.Split)
		}
		if !strings.Contains(c.Reason, "P1 blind synthetic") {
			t.Fatalf("case %s lacks synthetic provenance reason", c.ID)
		}
		if strings.Contains(strings.ToLower(c.Query+c.Topic), "orbit") {
			t.Fatalf("case %s reuses legacy fixture vocabulary", c.ID)
		}
		scenarioCount[c.Scenario]++
		if c.Scenario == "no_answer" {
			noAnswer++
			if len(c.Accept) != 0 {
				t.Fatalf("no_answer case %s has accept labels", c.ID)
			}
		} else {
			answerable++
			if len(c.Accept) == 0 || len(c.Forbid) == 0 {
				t.Fatalf("answerable case %s lacks accept/forbid labels", c.ID)
			}
			lang := "en"
			for _, r := range c.Query {
				if unicode.Is(unicode.Han, r) {
					lang = "zh"
					break
				}
			}
			answerableLanguage[lang]++
		}
		if (c.Scenario == "project") != (c.Project != "") {
			t.Fatalf("case %s project field does not match scenario", c.ID)
		}
	}
	if answerable != 16 || noAnswer != 8 {
		t.Fatalf("need 16 answerable and 8 no_answer, got %d and %d", answerable, noAnswer)
	}
	if provenance.Answerable != answerable || provenance.NoAnswer != noAnswer {
		t.Fatalf("provenance counts mismatch: %d/%d", provenance.Answerable, provenance.NoAnswer)
	}
	if answerableLanguage["en"] != 8 || answerableLanguage["zh"] != 8 {
		t.Fatalf("answerable language balance mismatch: %v", answerableLanguage)
	}
	wantCategories := []string{"identifier", "technical_identifier", "project", "no_answer"}
	if !sameStrings(provenance.Categories, wantCategories) {
		t.Fatalf("categories mismatch: %v", provenance.Categories)
	}
	for _, cat := range wantCategories {
		if scenarioCount[cat] == 0 {
			t.Fatalf("missing category %s", cat)
		}
	}
	if len(scenarioCount) != len(wantCategories) {
		t.Fatalf("unexpected categories: %v", scenarioCount)
	}

	snap, err := freeze(filepath.Join(base, provenance.Snapshot), now, cases)
	if err != nil {
		t.Fatal(err)
	}
	cases, ok = labels(data, snap.Bodies)
	if !ok {
		t.Fatal("cases failed source/evidence validation")
	}
	for p := range snap.Files {
		switch {
		case strings.HasPrefix(p, "experience/holdout/"):
		case strings.HasPrefix(p, "projects/"):
		case p == "profile/preferences.md" || p == "profile/decision-principles.md":
		case strings.HasPrefix(p, "daily/"):
		default:
			t.Fatalf("source outside blind snapshot layout: %s", p)
		}
	}
	for _, c := range cases {
		prefix := "experience/holdout/" + c.Topic + "/"
		topicDir := filepath.Join(base, provenance.Snapshot, "experience", "holdout", c.Topic)
		entries, err := os.ReadDir(topicDir)
		if err != nil || len(entries) == 0 {
			t.Fatalf("case %s topic %s has no owned source: %v", c.ID, c.Topic, err)
		}
		for _, a := range c.Accept {
			if !strings.HasPrefix(a.Ref, prefix) {
				t.Fatalf("case %s accept source outside topic: %s", c.ID, a.Ref)
			}
		}
		for _, f := range c.Forbid {
			if !strings.HasPrefix(f, prefix) {
				t.Fatalf("case %s forbid source outside topic: %s", c.ID, f)
			}
		}
		if c.Project != "" {
			if _, err := os.Stat(filepath.Join(base, provenance.Snapshot, "projects", c.Project+".md")); err != nil {
				t.Fatalf("case %s missing project source: %v", c.ID, err)
			}
		}
	}
}
