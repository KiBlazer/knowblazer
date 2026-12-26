package eval

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func matchEvalFixture(t *testing.T) (root, cases, cfgPath string, args []string) {
	t.Helper()
	root = t.TempDir()
	put(t, root, "experience/a.md", "http_server handles requests")
	cases = filepath.Join(root, "cases.jsonl")
	line := `{"id":"M1","topic":"synthetic-match","split":"dev","scenario":"no_answer","project":"","query":"HTTPServer","accept":[],"forbid":[],"reason":"synthetic no answer"}` + "\n"
	if err := os.WriteFile(cases, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgPath = filepath.Join(root, "match.json")
	cfg := `{"schema":1,"version":"test-v1","mechanisms":{"identifiers":{"enabled":false,"weight":0},"compound":{"enabled":true,"weight":16},"concepts":{"enabled":false,"weight":0,"max_expansions":8,"negation_guard":true},"fields":{"enabled":false,"path":0,"title":0,"body":0}},"dictionary":{"version":"empty","concepts":[]}}`
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	args = []string{"--repo", root, "--cases", cases, "--as-of", date, "--split", "dev", "--format", "json", "--redaction", "synthetic"}
	return root, cases, cfgPath, args
}

func TestMatchCLIReportPairingPrivacyAndDiagnostics(t *testing.T) {
	_, _, cfg, args := matchEvalFixture(t)
	base := runRawOK(t, args...)
	if base.Algorithm != AlgorithmBaseline {
		t.Fatalf("baseline algorithm changed: %s", base.Algorithm)
	}
	diagC := filepath.Join(t.TempDir(), "diag-c.json")
	c := runRawOK(t, append(append([]string{}, args...), "--match-config", cfg, "--diagnostics", diagC)...)
	if c.Algorithm == AlgorithmBaseline || !strings.HasPrefix(c.Algorithm, "P0-03-") || c.Schema != "1" || c.Scoring != "1" || c.Samples != 1 {
		t.Fatalf("candidate report header wrong: %+v", c)
	}
	if !strings.HasSuffix(c.Algorithm, "-off") {
		t.Fatalf("C algorithm should identify gate off: %s", c.Algorithm)
	}
	if c.Rows[0].Rejected || len(c.Rows[0].Ranked) == 0 {
		t.Fatalf("C should admit composite match above MinScore: %+v", c.Rows[0])
	}
	for _, cand := range c.Rows[0].Candidates {
		if cand.Admitted != (cand.Score >= c.MinScore) {
			t.Fatalf("Admitted does not follow final score: %+v", cand)
		}
	}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"HTTPServer", "http_server", "experience/", "handles requests"} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("report leaked private query/body/path: %s", raw)
		}
	}
	// D with fixed B-max28 keeps same pre-gate candidates/scores/admitted, then rejects whole group.
	dPath := filepath.Join(t.TempDir(), "d.json")
	d := runRawOK(t, append(append([]string{}, args...), "--match-config", cfg, "--experiment", "B", "--exp-max-score", "28", "--diagnostics", dPath)...)
	if d.Algorithm == c.Algorithm || !strings.HasPrefix(d.Algorithm, "P0-03-") || !strings.HasSuffix(d.Algorithm, "-B28") {
		t.Fatalf("D algorithm must identify config+gate: C=%s D=%s", c.Algorithm, d.Algorithm)
	}
	if !d.Rows[0].Rejected || len(d.Rows[0].Ranked) != 0 || len(d.Rows[0].Display) != 0 || len(d.Rows[0].Visible) != 0 || d.Rows[0].Costs["ExperienceBytes"] != 0 || d.Rows[0].Costs["PackBytes"] == 0 {
		t.Fatalf("D did not cleanly reject group: %+v", d.Rows[0])
	}
	for id, cc := range c.Rows[0].Candidates {
		dc, ok := d.Rows[0].Candidates[id]
		if !ok || cc != dc {
			t.Fatalf("D changed candidate pre-gate for %s: %+v vs %+v", id, cc, dc)
		}
	}
	// Diagnostics are private structured output and include both match and gate info; no raw query/body.
	var diagObj map[string]any
	diagBytes, err := os.ReadFile(dPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(diagBytes, &diagObj); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"Algorithm", "MatchConfig", "MatchRows", "Config", "Rows"} {
		if _, ok := diagObj[key]; !ok {
			t.Fatalf("diagnostics missing %s: %s", key, diagBytes)
		}
	}
	if strings.Contains(string(diagBytes), "HTTPServer") || strings.Contains(string(diagBytes), "handles requests") {
		t.Fatalf("diagnostics leaked raw query/body: %s", diagBytes)
	}
	// C diagnostics may omit gate Config/Rows when gate is off, but must contain match info.
	var diagCobj map[string]any
	cb, err := os.ReadFile(diagC)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(cb, &diagCobj); err != nil || diagCobj["MatchConfig"] == nil || diagCobj["MatchRows"] == nil {
		t.Fatalf("C diagnostics missing match details: %s", cb)
	}
	// D vs C baseline comparison locates the gate improvement; C replay is stable.
	cPath := filepath.Join(t.TempDir(), "c.json")
	if b, err := json.Marshal(c); err != nil {
		t.Fatal(err)
	} else if err := os.WriteFile(cPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
	dvc := runRawOK(t, append(append([]string{}, args...), "--match-config", cfg, "--experiment", "B", "--exp-max-score", "28", "--baseline", cPath)...)
	if len(dvc.Directions["improved"]) != 1 || dvc.Directions["improved"][0] != "M1" {
		t.Fatalf("D vs C gate improvement not localized: %+v", dvc.Directions)
	}
	cReplay := runRawOK(t, append(append([]string{}, args...), "--match-config", cfg, "--baseline", cPath)...)
	if len(cReplay.Directions["same"]) != 1 {
		t.Fatalf("C replay changed: %+v", cReplay.Directions)
	}
	// Different config yields distinct Algorithm; --experiment off with match is allowed.
	cfg2 := filepath.Join(t.TempDir(), "match2.json")
	rawCfg, _ := os.ReadFile(cfg)
	if err := os.WriteFile(cfg2, []byte(strings.Replace(string(rawCfg), `"weight":16`, `"weight":8`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	c2 := runRawOK(t, append(append([]string{}, args...), "--match-config", cfg2)...)
	if c2.Algorithm == c.Algorithm {
		t.Fatalf("Algorithm must distinguish config weights: %s", c2.Algorithm)
	}
	off := runRawOK(t, append(append([]string{}, args...), "--match-config", cfg, "--experiment", "off")...)
	if off.Algorithm != c.Algorithm {
		t.Fatalf("experiment off changed match algorithm")
	}
}

func TestMatchCLIValidationAndUnsupportedCombos(t *testing.T) {
	root, _, cfg, args := matchEvalFixture(t)
	// Baseline without match still works and is unchanged.
	runRawOK(t, args...)
	bad := [][]string{
		{"--match-config", cfg, "--experiment", "C", "--exp-anchor-min", "2", "--exp-anchor-coverage", "0.5"},
		{"--match-config", cfg, "--experiment", "D", "--exp-common-df", "0.2", "--exp-effective-min", "2", "--exp-effective-coverage", "0.6"},
		{"--match-config", cfg, "--experiment", "E", "--exp-anchor-min", "2", "--exp-anchor-coverage", "0.5", "--exp-common-df", "0.2", "--exp-effective-min", "2", "--exp-effective-coverage", "0.6"},
		{"--match-config", cfg, "--experiment", "B"},
		{"--match-config", cfg, "--experiment", "B", "--exp-max-score", "24"},
	}
	for i, extra := range bad {
		code, out, errs := runRaw(t, append(append([]string{}, args...), extra...)...)
		if code != 2 || len(out) != 0 || strings.TrimSpace(errs) == "" {
			t.Fatalf("bad combo %d: code=%d out=%q err=%q", i, code, out, errs)
		}
	}
	// Invalid config content/unknown field/schema -> exit 2.
	for i, content := range []string{
		`not json`,
		`{"schema":2}`,
		strings.Replace(readFileString(t, cfg), `"weight":16`, `"weight":0`, 1),
		strings.Replace(readFileString(t, cfg), `"weight":16`, `"weight":-1`, 1),
	} {
		badPath := filepath.Join(root, "bad-match.json")
		if err := os.WriteFile(badPath, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		code, out, errs := runRaw(t, append(append([]string{}, args...), "--match-config", badPath)...)
		if code != 2 || len(out) != 0 || strings.TrimSpace(errs) == "" {
			t.Fatalf("bad config %d: code=%d out=%q err=%q", i, code, out, errs)
		}
	}
	// Missing file -> runtime read failure exit 1; symlink -> path safety exit 2.
	missing := filepath.Join(root, "missing.json")
	if code, out, errs := runRaw(t, append(append([]string{}, args...), "--match-config", missing)...); code != 1 || len(out) != 0 || strings.TrimSpace(errs) == "" {
		t.Fatalf("missing config: code=%d out=%q err=%q", code, out, errs)
	}
	link := filepath.Join(root, "link.json")
	if err := os.Symlink(cfg, link); err == nil {
		if code, out, errs := runRaw(t, append(append([]string{}, args...), "--match-config", link)...); code != 2 || len(out) != 0 || strings.TrimSpace(errs) == "" {
			t.Fatalf("symlink config: code=%d out=%q err=%q", code, out, errs)
		}
	}
	// Diagnostics without either experiment or match config still fails.
	if code, out, errs := runRaw(t, append(append([]string{}, args...), "--diagnostics", filepath.Join(root, "x.json"))...); code != 2 || len(out) != 0 || strings.TrimSpace(errs) == "" {
		t.Fatalf("diagnostics without active feature: code=%d out=%q err=%q", code, out, errs)
	}
}

func readFileString(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
