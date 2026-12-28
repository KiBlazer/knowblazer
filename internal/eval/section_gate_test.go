package eval

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestSectionGateCLI(t *testing.T) {
	_, _, cfg, args := matchEvalFixture(t)
	for _, flags := range [][]string{{"--section-gate", "strict"}, {"--match-config", cfg, "--section-gate", "typo"}, {"--match-config", cfg, "--section-gate", "strict", "--experiment", "B", "--exp-max-score", "28"}} {
		if code, out, _ := runRaw(t, append(args, flags...)...); code != 2 || len(out) != 0 {
			t.Fatal(flags)
		}
	}
	for _, mode := range []string{"strict", "hybrid", "guarded"} {
		r := runRawOK(t, append(args, "--match-config", cfg, "--section-gate", mode)...)
		if !strings.Contains(r.Algorithm, "section-"+mode+"-v1") {
			t.Fatal(r.Algorithm)
		}
	}
}

func TestSectionHoldoutIntegrity(t *testing.T) {
	const root = "testdata/sectionholdout/"
	raw, err := os.ReadFile(root + "cases.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	cases, ok := labels(raw, nil)
	if !ok || len(cases) != 24 {
		t.Fatal("invalid cases")
	}
	now, err := time.Parse(time.RFC3339, "2026-12-27T12:00:00+08:00")
	if err != nil {
		t.Fatal(err)
	}
	snap, err := freeze(root+"snapshot", now, cases)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok = labels(raw, snap.Bodies); !ok {
		t.Fatal("evidence mismatch")
	}
	topics := map[string]bool{}
	negatives := 0
	for _, c := range cases {
		if c.Split != "holdout" || topics[c.Topic] {
			t.Fatal(c.ID)
		}
		topics[c.Topic] = true
		if len(c.Accept) == 0 {
			negatives++
		}
	}
	if negatives != 8 {
		t.Fatal(negatives)
	}
}
