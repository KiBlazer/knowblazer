package eval

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestP1CorpusStructure(t *testing.T) {
	const (
		base  = "testdata/p1"
		asOf  = "2026-04-18T10:30:00+08:00"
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
		LongShortPairs      []struct {
			Topic, Split, Scenario string
			ShortCase              string `json:"short_case"`
			LongCase               string `json:"long_case"`
		} `json:"long_short_pairs"`
		ProvenanceNotes string `json:"provenance_notes"`
	}
	rawProv, err := os.ReadFile(filepath.Join(base, "provenance.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(rawProv, &provenance); err != nil {
		t.Fatal(err)
	}
	if provenance.Schema != 1 || provenance.Corpus == "" || provenance.Owner != "P1-06" ||
		!strings.Contains(provenance.Origin, "synthetic") || provenance.ContainsPrivateData ||
		provenance.Redaction != "synthetic" || provenance.Cases != "cases.jsonl" || provenance.Snapshot != split ||
		provenance.AsOf != asOf || provenance.ProvenanceNotes == "" {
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
	if len(cases) < 30 {
		t.Fatalf("need 30+ cases, got %d", len(cases))
	}

	wantCategories := []string{"identifier", "chinese_task", "project", "cross_project", "conflict", "no_answer"}
	if !sameStrings(provenance.Categories, wantCategories) {
		t.Fatalf("categories mismatch: %v", provenance.Categories)
	}
	byCategory := map[string]map[string]int{}
	byID := map[string]Case{}
	byTopic := map[string]Case{}
	splitCounts := map[string]int{}
	for _, c := range cases {
		if _, exists := byID[c.ID]; exists {
			t.Fatalf("duplicate id %s", c.ID)
		}
		byID[c.ID] = c
		if prior, exists := byTopic[c.Topic]; exists && prior.Split != c.Split {
			t.Fatalf("topic %s crosses splits", c.Topic)
		}
		byTopic[c.Topic] = c
		if !strings.Contains(c.Reason, "P1 synthetic") {
			t.Fatalf("case %s lacks synthetic provenance reason", c.ID)
		}
		if strings.Contains(strings.ToLower(c.Query+c.Topic), "orbit") {
			t.Fatalf("case %s reuses legacy fixture vocabulary", c.ID)
		}
		if byCategory[c.Scenario] == nil {
			byCategory[c.Scenario] = map[string]int{}
		}
		byCategory[c.Scenario][c.Split]++
		splitCounts[c.Split]++
	}
	if splitCounts["dev"] < 10 || splitCounts["holdout"] < 10 {
		t.Fatalf("splits too small: %v", splitCounts)
	}
	for _, cat := range wantCategories {
		if byCategory[cat]["dev"] == 0 || byCategory[cat]["holdout"] == 0 {
			t.Fatalf("category %s missing from a split: %v", cat, byCategory[cat])
		}
	}
	if len(byCategory) != len(wantCategories) {
		t.Fatalf("unexpected categories: %v", byCategory)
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
		if !strings.HasPrefix(p, "experience/") {
			continue
		}
		rest := strings.TrimPrefix(p, "experience/")
		if !strings.HasPrefix(rest, "dev/") && !strings.HasPrefix(rest, "holdout/") {
			t.Fatalf("source outside split namespace: %s", p)
		}
	}

	usedRefs := map[string]map[string]bool{"dev": {}, "holdout": {}}
	forbiddenCases := map[string]int{}
	for _, c := range cases {
		prefix := "experience/" + c.Split + "/" + c.Topic + "/"
		topicDir := filepath.Join(base, provenance.Snapshot, "experience", c.Split, c.Topic)
		entries, err := os.ReadDir(topicDir)
		if err != nil || len(entries) == 0 {
			t.Fatalf("case %s topic %s has no owned source: %v", c.ID, c.Topic, err)
		}
		for _, a := range c.Accept {
			if !strings.HasPrefix(a.Ref, prefix) {
				t.Fatalf("case %s accept source outside topic: %s", c.ID, a.Ref)
			}
			usedRefs[c.Split][a.Ref] = true
		}
		for _, f := range c.Forbid {
			if !strings.HasPrefix(f, prefix) {
				t.Fatalf("case %s forbid source outside topic: %s", c.ID, f)
			}
			usedRefs[c.Split][f] = true
		}
		if len(c.Forbid) > 0 {
			forbiddenCases[c.Scenario]++
		}
	}
	for ref := range usedRefs["dev"] {
		if usedRefs["holdout"][ref] {
			t.Fatalf("source shared across splits: %s", ref)
		}
	}
	for _, cat := range []string{"identifier", "chinese_task", "project", "cross_project", "conflict"} {
		if forbiddenCases[cat] == 0 {
			t.Fatalf("category %s lacks adversarial forbid traps", cat)
		}
	}

	if len(provenance.LongShortPairs) < 5 {
		t.Fatalf("need at least 5 long/short pairs, got %d", len(provenance.LongShortPairs))
	}
	paired := map[string]bool{}
	pairCategories := map[string]int{}
	for _, p := range provenance.LongShortPairs {
		a, okA := byID[p.ShortCase]
		b, okB := byID[p.LongCase]
		if !okA || !okB || a.ID == b.ID {
			t.Fatalf("invalid long/short pair: %+v", p)
		}
		if paired[a.ID] || paired[b.ID] {
			t.Fatalf("case used in multiple pairs: %+v", p)
		}
		paired[a.ID], paired[b.ID] = true, true
		if a.Topic != p.Topic || b.Topic != p.Topic || a.Split != p.Split || b.Split != p.Split ||
			a.Scenario != p.Scenario || b.Scenario != p.Scenario || a.Project != b.Project ||
			!reflect.DeepEqual(a.Accept, b.Accept) || !sameStrings(a.Forbid, b.Forbid) {
			t.Fatalf("pair metadata or labels differ: %+v", p)
		}
		if a.Query == b.Query || utf8.RuneCountInString(a.Query) >= utf8.RuneCountInString(b.Query) {
			t.Fatalf("pair %s/%s is not short/long: %q vs %q", a.ID, b.ID, a.Query, b.Query)
		}
		pairCategories[p.Scenario]++
	}
	for _, cat := range wantCategories {
		if pairCategories[cat] == 0 {
			t.Fatalf("category %s lacks a long/short pair", cat)
		}
	}
}
