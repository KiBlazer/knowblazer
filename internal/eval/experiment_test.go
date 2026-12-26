package eval

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/knowblazer/knowblazer/internal/recall"
)

func experimentFixture(t *testing.T) (root, cases string, args []string) {
	t.Helper()
	root = t.TempDir()
	put(t, root, "experience/noise.md", "## 排查\n排查文件兼容权限失败查询优化")
	cases = filepath.Join(root, "cases.jsonl")
	line := `{"id":"E1","topic":"synthetic","split":"dev","scenario":"no_answer","project":"","query":"Redis Cluster 槽迁移超时怎么排查？","accept":[],"forbid":[],"reason":"synthetic no answer"}` + "\n"
	if err := os.WriteFile(cases, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	args = []string{"--repo", root, "--cases", cases, "--as-of", date, "--split", "dev", "--format", "json", "--redaction", "synthetic"}
	return root, cases, args
}

func TestExperimentCLIRejectsGenericFalsePositiveAndStaysSchemaCompatible(t *testing.T) {
	root, _, args := experimentFixture(t)
	base := runRawOK(t, args...)
	if base.Algorithm != AlgorithmBaseline || base.Schema != "1" || base.Scoring != "1" || base.Samples != 1 || base.Rows[0].Rejected || base.Rows[0].Costs["ExperienceBytes"] == 0 {
		t.Fatalf("unexpected baseline report: %+v row=%+v", base, base.Rows[0])
	}
	diagPath := filepath.Join(root, "diag.json")
	candArgs := append(append([]string{}, args...), "--experiment", "C", "--exp-anchor-min", "2", "--exp-anchor-coverage", "0.5", "--diagnostics", diagPath)
	code, out, errs := runRaw(t, candArgs...)
	if code != 0 || len(out) == 0 || strings.TrimSpace(errs) != "" {
		t.Fatalf("candidate run failed: code=%d err=%s", code, errs)
	}
	var cand Report
	if err := json.Unmarshal(out, &cand); err != nil {
		t.Fatal(err)
	}
	if cand.Algorithm == AlgorithmBaseline || !strings.HasPrefix(cand.Algorithm, "P0-02-C-min2-cov0.5") || cand.Schema != "1" || cand.Scoring != "1" {
		t.Fatalf("candidate algorithm/schema wrong: %q schema=%s scoring=%s", cand.Algorithm, cand.Schema, cand.Scoring)
	}
	row := cand.Rows[0]
	if !row.Rejected || len(row.Ranked) != 0 || len(row.Display) != 0 || len(row.Visible) != 0 || row.Costs["ExperienceBytes"] != 0 || row.Costs["PackBytes"] == 0 {
		t.Fatalf("candidate row not a clean group reject: %+v", row)
	}
	for _, c := range row.Candidates {
		if !c.Admitted || c.Score < cand.MinScore {
			t.Fatalf("Admitted must still reflect MinScore only: %+v", c)
		}
	}
	if strings.Contains(string(out), "anchor_coverage_below_threshold") || strings.Contains(string(out), "排查文件") || strings.Contains(string(out), "Redis") {
		t.Fatalf("report leaked private query/body or diagnostics: %s", out)
	}
	diagBytes, err := os.ReadFile(diagPath)
	if err != nil {
		t.Fatal(err)
	}
	var diag experimentDiagFile
	if err := json.Unmarshal(diagBytes, &diag); err != nil {
		t.Fatal(err)
	}
	if diag.Algorithm != cand.Algorithm || diag.Config == nil || diag.Config.Mode != "C" || len(diag.Rows) != 1 || diag.Rows[0].ID != "E1" || diag.Rows[0].Decision != "reject" || diag.Rows[0].Reason != "anchor_coverage_below_threshold" || diag.Rows[0].RawSelected != 1 || diag.Rows[0].AnchorCount != 2 {
		t.Fatalf("unexpected diagnostics file: %+v", diag)
	}
	if len(diag.Rows[0].Anchors) != 2 || diag.Rows[0].Anchors[0].Matched || diag.Rows[0].Anchors[0].Anchor == "" {
		t.Fatalf("anchor diagnostics missing: %+v", diag.Rows[0].Anchors)
	}
	// Candidate report can be compared against baseline and replayed with zero diff.
	basePath := filepath.Join(root, "base.json")
	baseBytes, _ := json.Marshal(base)
	if err := os.WriteFile(basePath, baseBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	compare := runRawOK(t, append(append([]string{}, candArgs...), "--baseline", basePath)...)
	if len(compare.Directions["improved"]) != 1 || len(compare.Directions["regressed"]) != 0 {
		t.Fatalf("expected improved no-answer row: %+v", compare.Directions)
	}
	candPath := filepath.Join(root, "cand.json")
	if err := os.WriteFile(candPath, out, 0o600); err != nil {
		t.Fatal(err)
	}
	replay := runRawOK(t, append(append([]string{}, candArgs...), "--baseline", candPath)...)
	if len(replay.Directions["same"]) != 1 || !reflect.DeepEqual(replay.Rows, cand.Rows) {
		t.Fatalf("candidate replay changed: %+v", replay.Directions)
	}
	// Experiment off is byte-row identical to the baseline path.
	off := runRawOK(t, append(append([]string{}, args...), "--experiment", "off")...)
	if off.Algorithm != AlgorithmBaseline || !reflect.DeepEqual(off.Rows, base.Rows) {
		t.Fatalf("experiment off changed baseline rows")
	}
	// Diagnostics require an active experiment.
	if code, out, errs := runRaw(t, append(append([]string{}, args...), "--diagnostics", filepath.Join(root, "x.json"))...); code != 2 || len(out) != 0 || errs == "" {
		t.Fatalf("diagnostics without experiment must fail: code=%d err=%q", code, errs)
	}
}

func runRawOK(t *testing.T, args ...string) Report {
	t.Helper()
	code, out, errs := runRaw(t, args...)
	if code != 0 || len(out) == 0 || strings.TrimSpace(errs) != "" {
		t.Fatalf("eval failed: code=%d out=%q err=%q", code, out, errs)
	}
	var r Report
	if err := json.Unmarshal(out, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestExperimentCLIValidationAndDistinctAlgorithmIDs(t *testing.T) {
	_, _, args := experimentFixture(t)
	for _, extra := range [][]string{
		{"--experiment", "X"},
		{"--experiment", "B", "--exp-max-score", "-1"},
		{"--experiment", "B"},
		{"--experiment", "C", "--exp-anchor-min", "0"},
		{"--experiment", "C", "--exp-anchor-coverage", "2"},
		{"--experiment", "D", "--exp-common-df", "0"},
		{"--experiment", "D", "--exp-effective-min", "0"},
		{"--experiment", "E", "--exp-combine", "xor"},
	} {
		code, out, errs := runRaw(t, append(append([]string{}, args...), extra...)...)
		if code != 2 || len(out) != 0 || strings.TrimSpace(errs) == "" {
			t.Fatalf("expected invalid option for %v: code=%d out=%q err=%q", extra, code, out, errs)
		}
	}
	ids := map[string]bool{AlgorithmBaseline: true}
	for _, exp := range []*recall.ExperimentConfig{
		{Mode: recall.ExperimentB, MaxScoreThreshold: 24},
		{Mode: recall.ExperimentC, AnchorMin: 2, AnchorCoverage: 0.5},
		{Mode: recall.ExperimentC, AnchorMin: 2, AnchorCoverage: 0.6},
		{Mode: recall.ExperimentD, CommonDFFraction: 0.2, EffectiveMin: 2, EffectiveCoverage: 0.6},
		{Mode: recall.ExperimentE, AnchorMin: 2, AnchorCoverage: 0.5, CommonDFFraction: 0.2, EffectiveMin: 2, EffectiveCoverage: 0.6, Combine: "or"},
	} {
		id := experimentAlgorithm(exp)
		if id == "" || id == AlgorithmBaseline || ids[id] {
			t.Fatalf("algorithm id not distinct: %q", id)
		}
		ids[id] = true
	}
	var b bytes.Buffer
	if experimentAlgorithm(&recall.ExperimentConfig{Mode: recall.ExperimentC, AnchorMin: 2, AnchorCoverage: 0.5}) != "P0-02-C-min2-cov0.5-v1" {
		b.WriteString("unexpected id")
	}
	if b.Len() != 0 {
		t.Fatal(b.String())
	}
}
