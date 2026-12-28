package eval

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/knowblazer/knowblazer/internal/recall"
)

const date = "2026-12-26T12:00:00+08:00"

func TestScore(t *testing.T) {
	var rows []Row
	for _, r := range []int{1, 3, 0} {
		rows = append(rows, Row{Rank: r, Answered: true})
	}
	rows = append(rows, Row{Rejected: true}, Row{})
	m := summary(rows)
	if m["Hit@1"].Sum != 1 || m["Hit@3"].Sum != 2 || *m["MRR@5"].Value != 4.0/9 || *m["Reject"].Value != .5 || summary(rows[:3])["Reject"].Value != nil {
		t.Fatal(m)
	}
}

func TestLabels(t *testing.T) {
	b, _ := os.ReadFile("testdata/cases.jsonl")
	if _, ok := labels(b, map[string]string{}); ok {
		t.Fatal("missing source")
	}
}

func TestGolden(t *testing.T) {
	now, _ := time.Parse(time.RFC3339, date)
	b, _ := os.ReadFile("testdata/golden.txt")
	tr := recall.Observe("testdata/snapshot", recall.Options{Task: "orbit"}, now)
	if !bytes.Equal(b, tr.Pack) || tr.Ranked[1] != tr.Display[4] {
		t.Fatal(string(tr.Pack))
	}
}

func put(t *testing.T, root, path, body string) {
	t.Helper()
	p := filepath.Join(root, path)
	if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(p, []byte(body), 0600); e != nil {
		t.Fatal(e)
	}
}

func TestDelivery(t *testing.T) {
	root := t.TempDir()
	now, _ := time.Parse(time.RFC3339, "2026-01-01T00:01:00+14:00")
	put(t, root, "daily/2025-12-31.md", "yesterday")
	put(t, root, "daily/2026-01-01.md", "today")
	put(t, root, "daily/2026-01-02.md", "tomorrow")
	put(t, root, "experience/other.md", "printer")
	path := "experience/test.md"
	for _, size := range []int{0, 5000, 8300} {
		put(t, root, path, strings.Repeat("## dup\nneedle "+strings.Repeat("a", size)+" tail\n", 5))
		s, e := freeze(root, now, nil)
		if e != nil {
			t.Fatal(e)
		}
		tr := recall.Observe(root, recall.Options{Task: "needle", Explain: true}, now)
		a, b := path+"#s1", path+"#s2"
		c := Case{Accept: []Answer{{b, "tail"}}, Forbid: []string{path + "#s4"}}
		r := score(c, tr, s.IDs, s.Bodies)
		if r.Rank != 2 || r.Metrics["MRR@5"] != .5 || r.Retained != (size == 0) || !r.ForbiddenRetrieved || size > 0 && tr.Visible[b] != "" {
			t.Fatalf("%d %+v", size, r)
		}
		if size == 0 {
			for _, w := range []string{"today", "yesterday", "00:01:00+14:00"} {
				if !bytes.Contains(tr.Pack, []byte(w)) {
					t.Fatal(w)
				}
			}
			if bytes.Contains(tr.Pack, []byte("tomorrow")) || bytes.Contains(tr.Pack, []byte("Diagnostics")) {
				t.Fatal("date or diagnostics")
			}
		}
		c.Accept = append(c.Accept, Answer{a, "tail"})
		if score(c, tr, s.IDs, s.Bodies).Retained != (size < 8192) {
			t.Fatal("equivalent source", size)
		}
		c.Accept = []Answer{{a, "needle"}}
		if !score(c, tr, s.IDs, s.Bodies).Retained {
			t.Fatal("prefix")
		}
	}
}

func TestCLI(t *testing.T) {
	root := t.TempDir()
	args := []string{"--repo", "testdata/snapshot", "--cases", "testdata/cases.jsonl", "--as-of", date, "--split", "all", "--format", "json", "--redaction", "synthetic"}
	run := func(code int, a ...string) Report {
		t.Helper()
		var out, err bytes.Buffer
		got := Run(a, &out, &err)
		if got != code || code != 0 && (out.Len() != 0 || err.Len() == 0) || strings.Contains(out.String()+err.String(), "orbit") || strings.Contains(out.String(), "experience/") {
			t.Fatal(got, err.String())
		}
		var r Report
		if code == 0 && json.Unmarshal(out.Bytes(), &r) != nil {
			t.Fatal("json")
		}
		return r
	}
	r := run(0, args...)
	if r.Samples != 5 || r.LatencyNS.N != 15 || r.Rows[0].Rank != 1 || r.Rows[1].Rank != 3 || r.Rows[2].Rank != 0 || !r.Rows[3].Rejected || r.Rows[4].Rejected || r.Groups["holdout"].Rates["MRR@5"].Value != nil {
		t.Fatal("fixture")
	}
	base := filepath.Join(root, "old")
	compareArgs := append(append([]string{}, args...), "--baseline", base)
	save := func() { b, _ := json.Marshal(r); put(t, root, "old", string(b)) }
	save()
	same := run(0, compareArgs...)
	if !reflect.DeepEqual(same.Rows, r.Rows) || len(same.Directions["same"]) != 5 {
		t.Fatal("replay")
	}
	r.Rows[0].Rank = 4
	r.Rows[1].Rank = 1
	for _, i := range []int{0, 1} {
		row := &r.Rows[i]
		_, forbidden := row.Metrics["Exposure"]
		row.Metrics = metrics(*row, forbidden)
	}
	groups := map[string][]Row{"overall": r.Rows}
	for _, row := range r.Rows {
		for _, k := range []string{row.Split, row.Scenario, row.Split + "/" + row.Scenario} {
			groups[k] = append(groups[k], row)
		}
	}
	r.Groups = map[string]Group{}
	for k, rows := range groups {
		r.Groups[k] = group(rows)
	}
	r.Algorithm = "other"
	save()
	changed := run(0, compareArgs...)
	if changed.Changes[0].Direction != "improved" || changed.Changes[1].Direction != "regressed" {
		t.Fatal(changed.Changes)
	}
	r.Scoring = "other"
	save()
	run(2, compareArgs...)
	run(2)
	run(2, append(args, "--repo", "../outside")...)
	run(1, append(args, "--repo", filepath.Join(root, "missing"))...)
	if e := os.Symlink("old", filepath.Join(root, "link")); e != nil {
		t.Skip(e)
	}
	run(2, append(args, "--baseline", filepath.Join(root, "link"))...)
	b, _ := os.ReadFile("testdata/cases.jsonl")
	for _, v := range [][2]string{{"Q2", "Q1"}, {"revision A", "unknown"}, {"orbit A", " "}, {"experience/1", "../escape"}, {"experience/3", "experience/2"}, {"\"project\": \"\"", "\"project\": \"../bad\""}, {"\"topic\": \"5\"", "\"topic\": \"1\""}} {
		put(t, root, "bad", strings.Replace(string(b), v[0], v[1], 1))
		run(2, append(args, "--cases", filepath.Join(root, "bad"))...)
	}
}

func TestConflictAndProject(t *testing.T) {
	root := t.TempDir()
	put(t, root, "projects/alpha.md", "alpha profile")
	put(t, root, "experience/alpha.md", "alpha release replaces legacy with stable")
	put(t, root, "experience/beta.md", "beta release keeps legacy")
	now, _ := time.Parse(time.RFC3339, date)
	c := Case{Project: "alpha", Query: "release", Accept: []Answer{{"experience/alpha.md#s1", "stable"}}, Forbid: []string{"experience/beta.md#s1"}}
	s, e := freeze(root, now, []Case{c})
	if e != nil {
		t.Fatal(e)
	}
	tr := recall.Observe(root, recall.Options{Task: c.Query, Project: c.Project}, now)
	r := score(c, tr, s.IDs, s.Bodies)
	if !r.Exposed || !r.Retained || !bytes.Contains(tr.Pack, []byte("alpha profile")) {
		t.Fatal(r)
	}
	if bytes.Contains(recall.Observe(root, recall.Options{Task: c.Query}, now).Pack, []byte("alpha profile")) {
		t.Fatal("implicit project")
	}
	if e := os.Symlink(filepath.Join(root, "projects"), filepath.Join(root, "experience", "link")); e == nil {
		if _, e := freeze(root, now, nil); e != invalid {
			t.Fatal("symlink")
		}
	}
}

func evalArgs() []string {
	return []string{"--repo", "testdata/snapshot", "--cases", "testdata/cases.jsonl", "--as-of", date, "--split", "all", "--format", "json", "--redaction", "synthetic"}
}

func runRaw(t *testing.T, args ...string) (int, []byte, string) {
	t.Helper()
	var out, errs bytes.Buffer
	code := Run(args, &out, &errs)
	return code, out.Bytes(), errs.String()
}

func freshReport(t *testing.T) []byte {
	t.Helper()
	code, out, errs := runRaw(t, evalArgs()...)
	if code != 0 {
		t.Fatalf("baseline run failed: %d %s", code, errs)
	}
	return out
}

func reportObject(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var obj map[string]any
	if err := json.Unmarshal(b, &obj); err != nil {
		t.Fatal(err)
	}
	return obj
}

func reportRow(o map[string]any, i int) map[string]any {
	return o["Rows"].([]any)[i].(map[string]any)
}

func compareMutated(t *testing.T, base []byte, edit func(map[string]any)) (int, []byte, string) {
	t.Helper()
	obj := reportObject(t, base)
	edit(obj)
	b, err := json.Marshal(obj)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "baseline.json")
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	args := append(evalArgs(), "--baseline", path)
	return runRaw(t, args...)
}

func TestBaselineRejectsIncompleteAndInconsistentReports(t *testing.T) {
	base := freshReport(t)
	cases := []struct {
		name string
		edit func(map[string]any)
	}{
		{"missing Rank", func(o map[string]any) { delete(reportRow(o, 0), "Rank") }},
		{"null Rank", func(o map[string]any) { reportRow(o, 0)["Rank"] = nil }},
		{"missing Rejected", func(o map[string]any) { delete(reportRow(o, 0), "Rejected") }},
		{"null Rejected", func(o map[string]any) { reportRow(o, 0)["Rejected"] = nil }},
		{"missing Retained", func(o map[string]any) { delete(reportRow(o, 0), "Retained") }},
		{"null Retained", func(o map[string]any) { reportRow(o, 0)["Retained"] = nil }},
		{"missing Answered", func(o map[string]any) { delete(reportRow(o, 0), "Answered") }},
		{"null Answered", func(o map[string]any) { reportRow(o, 0)["Answered"] = nil }},
		{"missing Metrics", func(o map[string]any) { delete(reportRow(o, 0), "Metrics") }},
		{"null Metrics", func(o map[string]any) { reportRow(o, 0)["Metrics"] = nil }},
		{"missing MRR metric", func(o map[string]any) { delete(reportRow(o, 0)["Metrics"].(map[string]any), "MRR@5") }},
		{"null metric value", func(o map[string]any) { reportRow(o, 0)["Metrics"].(map[string]any)["MRR@5"] = nil }},
		{"wrong Rank type", func(o map[string]any) { reportRow(o, 0)["Rank"] = "1" }},
		{"wrong Rejected type", func(o map[string]any) { reportRow(o, 0)["Rejected"] = "false" }},
		{"Rank and Metrics disagree", func(o map[string]any) { reportRow(o, 0)["Rank"] = float64(4) }},
		{"Retained and Metrics disagree", func(o map[string]any) { reportRow(o, 0)["Retained"] = false }},
		{"Rejected and Ranked disagree", func(o map[string]any) { reportRow(o, 2)["Rejected"] = false }},
		{"Rank out of range", func(o map[string]any) { reportRow(o, 0)["Rank"] = float64(9) }},
		{"Display not permutation", func(o map[string]any) { reportRow(o, 0)["Display"] = []any{"S000001"} }},
		{"missing Algorithm", func(o map[string]any) { delete(o, "Algorithm") }},
		{"null Evaluator", func(o map[string]any) { o["Evaluator"] = nil }},
		{"missing Rows", func(o map[string]any) { delete(o, "Rows") }},
		{"MinScore mismatch", func(o map[string]any) { o["MinScore"] = 0.2 }},
		{"TopK mismatch", func(o map[string]any) { o["TopK"] = float64(4) }},
		{"Split mismatch", func(o map[string]any) { o["Split"] = "dev" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, out, errs := compareMutated(t, base, tc.edit)
			if code != 2 || len(out) != 0 || strings.TrimSpace(errs) == "" {
				t.Fatalf("code=%d out=%q err=%q", code, out, errs)
			}
		})
	}
}

func TestBaselineAcceptsLegalZeroValuesAndCrossAlgorithm(t *testing.T) {
	base := freshReport(t)
	cases := []struct {
		name string
		edit func(map[string]any)
	}{
		{"cross algorithm", func(o map[string]any) { o["Algorithm"] = "other-algorithm" }},
		{"legal answered miss", func(o map[string]any) {
			r := reportRow(o, 0)
			r["Rank"] = float64(0)
			r["Retained"] = false
			r["Metrics"] = map[string]any{"Hit@1": float64(0), "Hit@3": float64(0), "MRR@5": float64(0)}
		}},
		{"legal evidence not retained", func(o map[string]any) {
			r := reportRow(o, 1)
			r["Retained"] = false
			r["Metrics"].(map[string]any)["Retention"] = float64(0)
		}},
		{"legal no answer not rejected", func(o map[string]any) {
			r := reportRow(o, 4)
			if r["Rejected"] != false || r["Answered"] != false || r["Rank"] != float64(0) {
				t.Fatal("fixture changed")
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, out, errs := compareMutated(t, base, tc.edit)
			if code != 0 || len(out) == 0 || strings.TrimSpace(errs) != "" {
				t.Fatalf("code=%d out=%q err=%q", code, out, errs)
			}
			var r Report
			if err := json.Unmarshal(out, &r); err != nil {
				t.Fatal(err)
			}
			if len(r.Directions["same"])+len(r.Directions["improved"])+len(r.Directions["regressed"]) != 5 {
				t.Fatal(r.Directions)
			}
		})
	}
}

func TestEvaluatorIdentityIsTruthfulAndTraceable(t *testing.T) {
	if got := evaluatorLabel("", "902466222ac82d9c632b2948a680e90abb899259", true, true); got != "P0-01-v1+uncommitted" {
		t.Fatalf("dirty source labelled as committed: %q", got)
	}
	if got := evaluatorLabel("", "902466222ac82d9c632b2948a680e90abb899259", false, true); got != "P0-01-v1@902466222ac8" {
		t.Fatalf("clean source not traceable: %q", got)
	}
	if got := evaluatorLabel("", "", false, false); got != "P0-01-v1+uncommitted" {
		t.Fatalf("missing VCS info not marked uncommitted: %q", got)
	}
	if got := evaluatorLabel("abcdef0123456789abcdef0123456789abcdef01", "", false, false); got != "P0-01-v1@abcdef012345" {
		t.Fatalf("explicit freeze stamp not used: %q", got)
	}
	code, out, errs := runRaw(t, evalArgs()...)
	if code != 0 {
		t.Fatal(code, errs)
	}
	var r Report
	if err := json.Unmarshal(out, &r); err != nil {
		t.Fatal(err)
	}
	if r.Schema != "1" || r.Scoring != "1" || r.Algorithm != "9024662+scope-v1" || r.Evaluator == "" || r.Evaluator == r.Algorithm {
		t.Fatalf("versions not distinguished: %+v", r.Conditions)
	}
}
