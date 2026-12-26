package recall

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
)

func matchCfg(t *testing.T, raw string) *MatchConfig {
	t.Helper()
	c, err := ParseMatchConfig([]byte(raw))
	if err != nil {
		t.Fatalf("ParseMatchConfig: %v", err)
	}
	return c
}

func matchConfigJSON(m1, m2, m3 bool, w1, w2, w3 float64, fields bool, path, title, body float64, dict string) string {
	if dict == "" {
		dict = `{"version":"empty","concepts":[]}`
	}
	return fmt.Sprintf(`{"schema":1,"version":"test-v1","mechanisms":{"identifiers":{"enabled":%t,"weight":%g},"compound":{"enabled":%t,"weight":%g},"concepts":{"enabled":%t,"weight":%g,"max_expansions":8,"negation_guard":true},"fields":{"enabled":%t,"path":%g,"title":%g,"body":%g}},"dictionary":%s}`,
		m1, w1, m2, w2, m3, w3, fields, path, title, body, dict)
}

func TestMatchConfigValidationAndDeterministicHash(t *testing.T) {
	valid := matchConfigJSON(true, false, false, 16, 0, 0, false, 0, 0, 0, "")
	c := matchCfg(t, valid)
	if c.Hash() == "" || c.Hash() != matchCfg(t, valid).Hash() {
		t.Fatalf("hash not deterministic")
	}
	other := matchCfg(t, matchConfigJSON(true, false, false, 12, 0, 0, false, 0, 0, 0, ""))
	if c.Hash() == other.Hash() {
		t.Fatalf("hash must distinguish weights")
	}
	bad := []string{
		`not json`,
		`{"schema":2}`,
		strings.Replace(valid, `"schema":1`, `"schema":2`, 1),
		strings.Replace(valid, `"weight":16`, `"weight":-1`, 1),
		strings.Replace(valid, `"weight":16`, `"weight":0`, 1),
		`{"schema":1,"version":"v","mechanisms":{"identifiers":{"enabled":false,"weight":0},"compound":{"enabled":false,"weight":0},"concepts":{"enabled":false,"weight":0,"max_expansions":8,"negation_guard":true},"fields":{"enabled":false,"path":0,"title":0,"body":0}},"dictionary":{"version":"x","concepts":[]}}`,
		strings.Replace(valid, `"schema":1`, `"schema":1,"unknown":1`, 1),
		matchConfigJSON(false, false, true, 0, 0, 16, false, 0, 0, 0, `{"version":"empty","concepts":[]}`),
		matchConfigJSON(false, false, false, 0, 0, 0, true, 0, 0, 0, ""),
		matchConfigJSON(false, false, false, 0, 0, 0, true, -0.1, 0.5, 0.5, ""),
		matchConfigJSON(false, false, true, 0, 0, 16, false, 0, 0, 0, `{"version":"v","concepts":[{"id":"dup","aliases":["a"]},{"id":"dup","aliases":["b"]}]}`),
		matchConfigJSON(false, false, true, 0, 0, 16, false, 0, 0, 0, `{"version":"v","concepts":[{"id":"ok","aliases":["a",""]}]}`),
		matchConfigJSON(false, false, true, 0, 0, 16, false, 0, 0, 0, `{"version":"v","concepts":[{"id":"","aliases":["a"]}]}`),
	}
	for i, raw := range bad {
		if _, err := ParseMatchConfig([]byte(raw)); err == nil {
			t.Fatalf("bad config %d accepted", i)
		}
	}
}

func TestMatchOffAndEmptyInputsStable(t *testing.T) {
	root := expRoot(t, map[string]string{
		"profile/preferences.md": "prefs stay",
		"experience/a.md":        "缓存 超时 配置 权限 失败 查询 优化",
	})
	now := expNow(t)
	query := "缓存超时配置怎么排查"
	base := Observe(root, Options{Task: query}, now)
	off := Observe(root, Options{Task: query, Match: nil}, now)
	if !bytes.Equal(base.Pack, off.Pack) || fmt.Sprint(base.Ranked) != fmt.Sprint(off.Ranked) || off.Match != nil {
		t.Fatalf("nil match changed baseline")
	}
	genBase, err := Generate(root, Options{Task: query})
	if err != nil {
		t.Fatal(err)
	}
	genOff, err := Generate(root, Options{Task: query, Match: nil})
	if err != nil || !bytes.Equal(genBase, genOff) {
		t.Fatalf("Generate off changed: %v", err)
	}
	cfg := matchCfg(t, matchConfigJSON(true, true, true, 8, 8, 8, true, 0.2, 0.3, 0.5, `{"version":"v","concepts":[{"id":"cache","aliases":["缓存","cache"]}]}`))
	empty := expRoot(t, map[string]string{"experience/a.md": "printer driver"})
	tr := Observe(empty, Options{Task: "zzzzunknown", Match: cfg}, now)
	if len(tr.Ranked) != 0 || tr.Err != nil || tr.Match == nil {
		t.Fatalf("empty candidates match diagnostics: %+v err=%v", tr.Match, tr.Err)
	}
	punctuation := Observe(root, Options{Task: "!!!", Match: cfg}, now)
	if len(punctuation.Ranked) != 0 || punctuation.Err != nil {
		t.Fatalf("punctuation query changed: %+v", punctuation.Err)
	}
	if _, err := Generate(root, Options{Task: "", Match: cfg}); err == nil {
		t.Fatal("empty task must fail")
	}
}

func TestM1ExactIdentifiersBoundariesDedupe(t *testing.T) {
	now := expNow(t)
	files := map[string]string{
		"experience/target.md":    "# Target\n\nconfig.yaml controls service ports",
		"experience/substring.md": "# Sub\n\nmyconfig.yaml and config.yaml.bak and config.yaml2",
		"experience/noise.md":     "# Noise\n\n请检查加载问题",
	}
	root := expRoot(t, files)
	query := "请检查 config.yaml 的加载问题"
	base := Observe(root, Options{Task: query}, now)
	cfg := matchCfg(t, matchConfigJSON(true, false, false, 16, 0, 0, false, 0, 0, 0, ""))
	got := Observe(root, Options{Task: query, Match: cfg}, now)
	if got.Match == nil || got.Match.M1Query != 1 || got.Match.M1Matched < 1 {
		t.Fatalf("M1 diagnostics: %+v", got.Match)
	}
	baseTarget := base.Candidates["experience/target.md#s1"].Score
	gotTarget := got.Candidates["experience/target.md#s1"].Score
	if delta := gotTarget - baseTarget; math.Abs(delta-16) > 1e-9 {
		t.Fatalf("exact identifier delta = %v, want 16", delta)
	}
	baseSub := base.Candidates["experience/substring.md#s1"].Score
	gotSub := got.Candidates["experience/substring.md#s1"].Score
	if math.Abs(gotSub-baseSub) > 1e-12 {
		t.Fatalf("substring/extended identifier must not match: delta=%v", gotSub-baseSub)
	}
	if got.Candidates["experience/noise.md#s1"].Score != base.Candidates["experience/noise.md#s1"].Score {
		t.Fatalf("non-identifier doc changed")
	}
	if got.Ranked[0] != "experience/target.md#s1" {
		t.Fatalf("M1 did not lift exact identifier doc: %v", got.Ranked)
	}
	// Repeated query identifier and repeated doc occurrence count once.
	dupCfg := matchCfg(t, matchConfigJSON(true, false, false, 16, 0, 0, false, 0, 0, 0, ""))
	dupRoot := expRoot(t, map[string]string{"experience/a.md": "config.yaml config.yaml config.yaml"})
	dupBase := Observe(dupRoot, Options{Task: "config.yaml config.yaml"}, now)
	dup := Observe(dupRoot, Options{Task: "config.yaml config.yaml", Match: dupCfg}, now)
	if dup.Match.M1Query != 1 {
		t.Fatalf("query identifier not deduped: %+v", dup.Match)
	}
	if delta := dup.Candidates["experience/a.md#s1"].Score - dupBase.Candidates["experience/a.md#s1"].Score; math.Abs(delta-16) > 1e-9 {
		t.Fatalf("duplicate identifier/frequency double counted: %v", delta)
	}
	// Case-insensitivity and boundary cases: version/token/option/extension.
	cases := []struct {
		name, query, body string
		wantSuffix        float64
	}{
		{"case", "Config.YAML", "config.yaml", 16},
		{"trailing punctuation", "config.yaml", "`config.yaml`.", 16},
		{"wrong extension", "main.go", "main.js", 0},
		{"version exact", "v1.2.3", "upgrade to v1.2.3 now", 16},
		{"version near", "v1.2.3", "v1.2.30 and v1.2.3.1 and v1.2", 0},
		{"option exact", "--max-old", "--max-old=1 and --max-old", 16},
		{"option longer", "--max-old", "--max-older", 0},
		{"short option exact", "-f", "run -f here", 16},
		{"short option longer", "-f", "run -foo", 0},
		{"path query exact other path", "src/main.go", "other/main.go", 0},
		{"path query exact same path", "src/main.go", "fix src/main.go", 16},
		{"namespace exact", "ShopCart::create_order", "call ShopCart::create_order now", 16},
		{"namespace longer", "ShopCart::create_order", "ShopCart::create_order_v2", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := expRoot(t, map[string]string{"experience/a.md": tc.body})
			b := Observe(r, Options{Task: tc.query}, now)
			g := Observe(r, Options{Task: tc.query, Match: cfg}, now)
			score, ok := g.Candidates["experience/a.md#s1"]
			bs := b.Candidates["experience/a.md#s1"].Score
			if !ok {
				// Admitted can be absent if both scores are below MinScore; score delta still check via trace candidates.
				score = g.Candidates["experience/a.md#s1"]
			}
			// Candidate map holds all candidates regardless of admission.
			if delta := score.Score - bs; math.Abs(delta-tc.wantSuffix) > 1e-9 {
				t.Fatalf("delta=%v want=%v (base=%v got=%v)", delta, tc.wantSuffix, bs, score.Score)
			}
		})
	}
}

func TestM2CompoundSplittingAndShortFragmentProtection(t *testing.T) {
	now := expNow(t)
	cfg := matchCfg(t, matchConfigJSON(false, true, false, 0, 16, 0, false, 0, 0, 0, ""))
	cases := []struct {
		name, query string
		body        string
		want        float64
	}{
		{"camel to snake", "HTTPServer", "the http_server handles requests", 16},
		{"snake to camel", "http_server", "the HTTPServer handles requests", 16},
		{"hyphen variant", "HTTPServer", "http-server config", 16},
		{"concatenated to snake", "http_server", "the httpserver config", 16},
		{"single component no bridge", "server", "http_server config", 0},
		{"unrelated server fragment", "HTTPServer", "server server server server", 0},
		{"camel to camel exact", "HTTPServer", "HTTPServer", 16},
		{"digit boundary exact", "HTTP2Server", "http_2_server", 16},
		{"digit boundary missing component", "HTTP2Server", "http_server", 0},
		{"kebab to camel", "http-server", "HTTPServer", 16},
		{"pascal boundary", "GetUserName", "get_user_name", 16},
		{"partial component no bonus", "HTTPServer", "http only", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := expRoot(t, map[string]string{"experience/a.md": tc.body})
			b := Observe(r, Options{Task: tc.query}, now)
			g := Observe(r, Options{Task: tc.query, Match: cfg}, now)
			delta := g.Candidates["experience/a.md#s1"].Score - b.Candidates["experience/a.md#s1"].Score
			if math.Abs(delta-tc.want) > 1e-9 {
				t.Fatalf("delta=%v want=%v base=%v got=%v", delta, tc.want, b.Candidates["experience/a.md#s1"].Score, g.Candidates["experience/a.md#s1"].Score)
			}
		})
	}
	// Repeated occurrences do not sum bonus.
	root := expRoot(t, map[string]string{"experience/a.md": "http_server http_server http_server"})
	base := Observe(root, Options{Task: "HTTPServer"}, now)
	got := Observe(root, Options{Task: "HTTPServer", Match: cfg}, now)
	if delta := got.Candidates["experience/a.md#s1"].Score - base.Candidates["experience/a.md#s1"].Score; math.Abs(delta-16) > 1e-9 {
		t.Fatalf("repeated composite tokens double counted: %v", delta)
	}
}

func TestM3ConceptMappingBoundaryNegationPolysemyAndCaps(t *testing.T) {
	now := expNow(t)
	dict := `{"version":"test-concepts","concepts":[{"id":"cache","aliases":["缓存","cache"]},{"id":"permission","aliases":["权限","permission","chmod"]},{"id":"finance","aliases":["bank","银行"]},{"id":"river","aliases":["bank","河岸"]}]}`
	cfg := matchCfg(t, matchConfigJSON(false, false, true, 0, 0, 16, false, 0, 0, 0, dict))
	// Bilingual mapping both directions + boundary protection.
	for _, tc := range []struct {
		name, query, body string
		want              float64
	}{
		{"zh query en doc", "缓存失效怎么处理", "Enable cache invalidation", 16},
		{"en query zh doc", "cache problem", "缓存失效处理", 16},
		{"english boundary no substring", "cache", "cachet mycache cached", 0},
		{"multi concept weighted", "权限 缓存", "permission and cache config", 16},
		{"negated zh no expansion", "不要使用缓存", "Enable cache", 0},
		{"negated en no expansion", "avoid cache", "Enable cache", 0},
		{"pure english preserved", "cache", "cache config", 16},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := expRoot(t, map[string]string{"experience/a.md": tc.body})
			b := Observe(r, Options{Task: tc.query}, now)
			g := Observe(r, Options{Task: tc.query, Match: cfg}, now)
			delta := g.Candidates["experience/a.md#s1"].Score - b.Candidates["experience/a.md#s1"].Score
			if math.Abs(delta-tc.want) > 1e-9 {
				t.Fatalf("delta=%v want=%v diag=%+v", delta, tc.want, g.Match)
			}
		})
	}
	neg := Observe(expRoot(t, map[string]string{"experience/a.md": "cache"}), Options{Task: "不要使用缓存", Match: cfg}, now)
	if neg.Match.M3Query != 0 || neg.Match.M3Negated < 1 {
		t.Fatalf("negation diagnostics wrong: %+v", neg.Match)
	}
	// max_expansions caps expansions deterministically; finance vs river sorted by ID.
	capDict := `{"version":"test-concepts","concepts":[{"id":"finance","aliases":["bank"]},{"id":"river","aliases":["bank"]}]}`
	capCfg := matchCfg(t, matchConfigJSON(false, false, true, 0, 0, 16, false, 0, 0, 0, capDict))
	one := Observe(expRoot(t, map[string]string{"experience/a.md": "bank"}), Options{Task: "bank", Match: capCfg}, now)
	if one.Match.M3Query != 2 {
		t.Fatalf("polysemous alias should trigger both concepts before cap? got %+v", one.Match)
	}
	// Cap field is config JSON; build variant with max_expansions=1.
	oneJSON := strings.Replace(matchConfigJSON(false, false, true, 0, 0, 16, false, 0, 0, 0, capDict), `"max_expansions":8`, `"max_expansions":1`, 1)
	oneCfg := matchCfg(t, oneJSON)
	r := expRoot(t, map[string]string{"experience/a.md": "bank"})
	one = Observe(r, Options{Task: "bank", Match: oneCfg}, now)
	if one.Match.M3Query > 1 || one.Match.M3Matched > 1 {
		t.Fatalf("max_expansions not enforced: %+v", one.Match)
	}
}

func TestM4FieldWeightsIndependentSourcesAndFallbacks(t *testing.T) {
	now := expNow(t)
	titleCfg := matchCfg(t, matchConfigJSON(false, false, false, 0, 0, 0, true, 0.1, 0.8, 0.1, ""))
	bodyCfg := matchCfg(t, matchConfigJSON(false, false, false, 0, 0, 0, true, 0.1, 0.1, 0.8, ""))
	pathCfg := matchCfg(t, matchConfigJSON(false, false, false, 0, 0, 0, true, 0.7, 0.1, 0.2, ""))
	// Path-only match: M4 path weighting changes score deterministically.
	pathRoot := expRoot(t, map[string]string{"experience/needleword.md": "unrelated filler text"})
	bp := Observe(pathRoot, Options{Task: "needleword"}, now)
	hp := Observe(pathRoot, Options{Task: "needleword", Match: pathCfg}, now)
	hb := Observe(pathRoot, Options{Task: "needleword", Match: bodyCfg}, now)
	if bp.Candidates["experience/needleword.md#s1"].Score <= 0 || hp.Candidates["experience/needleword.md#s1"].Score <= hb.Candidates["experience/needleword.md#s1"].Score {
		t.Fatalf("path field weighting not applied: path=%v body=%v", hp.Candidates["experience/needleword.md#s1"].Score, hb.Candidates["experience/needleword.md#s1"].Score)
	}
	// Title/body conflict: title-heavy favors title match; body-heavy favors body match.
	conflictRoot := expRoot(t, map[string]string{
		"experience/a.md": "# DocA\n\n## needleword\n\nother filler body",
		"experience/b.md": "# DocB\n\n## other heading\n\nneedleword other filler body",
	})
	bt := Observe(conflictRoot, Options{Task: "needleword"}, now)
	ht := Observe(conflictRoot, Options{Task: "needleword", Match: titleCfg}, now)
	hbody := Observe(conflictRoot, Options{Task: "needleword", Match: bodyCfg}, now)
	if bt.Candidates["experience/a.md#s1"].Score == bt.Candidates["experience/b.md#s1"].Score {
		// baseline may differ due path tokens; ranking is what matters for field weights
	}
	if ht.Candidates["experience/a.md#s1"].Score <= ht.Candidates["experience/b.md#s1"].Score {
		t.Fatalf("title-heavy should prefer title match: a=%v b=%v", ht.Candidates["experience/a.md#s1"].Score, ht.Candidates["experience/b.md#s1"].Score)
	}
	if hbody.Candidates["experience/b.md#s1"].Score <= hbody.Candidates["experience/a.md#s1"].Score {
		t.Fatalf("body-heavy should prefer body match: b=%v a=%v", hbody.Candidates["experience/b.md#s1"].Score, hbody.Candidates["experience/a.md#s1"].Score)
	}
	// No subheading single-section file: absent title falls back to body deterministically.
	fallbackRoot := expRoot(t, map[string]string{
		"experience/single.md": "needleword only in body",
		"experience/titled.md": "# Titled\n\n## Heading\n\nneedleword only in body",
	})
	hf := Observe(fallbackRoot, Options{Task: "needleword", Match: titleCfg}, now)
	if hf.Candidates["experience/single.md#s1"].Score <= 0 || hf.Candidates["experience/titled.md#s1"].Score <= 0 {
		t.Fatalf("fallback docs not scored: %+v", hf.Candidates)
	}
	if hf.Candidates["experience/single.md#s1"].Score <= hf.Candidates["experience/titled.md#s1"].Score {
		t.Fatalf("missing-title fallback should add title weight to body: single=%v titled=%v", hf.Candidates["experience/single.md#s1"].Score, hf.Candidates["experience/titled.md#s1"].Score)
	}
	// Field weights also modulate mechanism bonus by matching field.
	fieldRoot := expRoot(t, map[string]string{
		"experience/title.md": "# T\n\n## Config.YAML\n\nbody",
		"experience/body.md":  "# B\n\n## Heading\n\nConfig.YAML",
	})
	titleID := matchCfg(t, matchConfigJSON(true, false, false, 16, 0, 0, true, 0.1, 0.8, 0.1, ""))
	htitle := Observe(fieldRoot, Options{Task: "config.yaml", Match: titleID}, now)
	bodyID := matchCfg(t, matchConfigJSON(true, false, false, 16, 0, 0, true, 0.1, 0.1, 0.8, ""))
	hbodyID := Observe(fieldRoot, Options{Task: "config.yaml", Match: bodyID}, now)
	if htitle.Candidates["experience/title.md#s1"].Score <= htitle.Candidates["experience/body.md#s1"].Score ||
		hbodyID.Candidates["experience/body.md#s1"].Score <= hbodyID.Candidates["experience/title.md#s1"].Score {
		t.Fatalf("field factor not applied to feature bonus: title=%+v body=%+v", htitle.Candidates, hbodyID.Candidates)
	}
}

func TestMatchDeterminismBoundsAndGatePairedSemantics(t *testing.T) {
	now := expNow(t)
	cfg := matchCfg(t, matchConfigJSON(true, true, true, 16, 16, 16, true, 0.2, 0.3, 0.5, `{"version":"v","concepts":[{"id":"cache","aliases":["缓存","cache"]}]}`))
	root := expRoot(t, map[string]string{
		"profile/preferences.md": "prefs stay",
		"experience/a.md":        "# A\n\n## HTTPServer\n\nconfig.yaml cache invalidation",
		"experience/b.md":        "# B\n\n## Other\n\nconfig.yaml cache invalidation",
	})
	query := "HTTPServer config.yaml 缓存"
	first := Observe(root, Options{Task: query, Match: cfg}, now)
	for i := 0; i < 10; i++ {
		again := Observe(root, Options{Task: query, Match: cfg}, now)
		if !bytes.Equal(first.Pack, again.Pack) || fmt.Sprint(first.Ranked) != fmt.Sprint(again.Ranked) || fmt.Sprint(first.Candidates) != fmt.Sprint(again.Candidates) {
			t.Fatalf("non-deterministic result")
		}
	}
	for ref, c := range first.Candidates {
		if math.IsNaN(c.Score) || math.IsInf(c.Score, 0) || c.Score < 0 || c.Admitted != (c.Score >= DefaultMinScore) {
			t.Fatalf("invalid candidate %s: %+v", ref, c)
		}
	}
	// Score is bounded additive: max bonus <= sum enabled weights.
	for ref, c := range first.Candidates {
		if !strings.Contains(ref, "experience/") {
			continue
		}
		base := Observe(root, Options{Task: query}, now).Candidates[ref].Score
		if c.Score-base > 48+1e-9 {
			t.Fatalf("bonus exceeds sum of weights: %v", c.Score-base)
		}
	}
	// C vs D paired semantics: same pre-gate candidates/scores/priorities/admitted and Match diagnostics; D only clears selection.
	c := Observe(root, Options{Task: query, Match: cfg}, now)
	low := Observe(root, Options{Task: query, Match: cfg, Experiment: &ExperimentConfig{Mode: ExperimentB, MaxScoreThreshold: 1000}}, now)
	if fmt.Sprint(c.Candidates) != fmt.Sprint(low.Candidates) || fmt.Sprint(c.Match) != fmt.Sprint(low.Match) {
		t.Fatalf("gate changed pre-gate candidates/match diagnostics")
	}
	if low.Experiment == nil || low.Experiment.Decision != "reject" || len(low.Ranked) != 0 || len(low.Display) != 0 || len(low.Visible) != 0 {
		t.Fatalf("expected clean gate reject: %+v", low.Experiment)
	}
	text := string(low.Pack)
	if !strings.Contains(text, "prefs stay") || !strings.Contains(text, "_No matching memory found._") || strings.Contains(text, "config.yaml cache invalidation") {
		t.Fatalf("gate reject context/pack wrong:\n%s", text)
	}
	// Boundary: threshold exactly equal to selected max retains; threshold above rejects.
	max := c.Match.SelectedFinalMax
	at := Observe(root, Options{Task: query, Match: cfg, Experiment: &ExperimentConfig{Mode: ExperimentB, MaxScoreThreshold: max}}, now)
	if at.Experiment.Decision != "retain" || len(at.Ranked) == 0 || fmt.Sprint(at.Ranked) != fmt.Sprint(c.Ranked) || !bytes.Equal(at.Pack, c.Pack) {
		t.Fatalf("boundary equality must retain unchanged C output: %+v", at.Experiment)
	}
	above := Observe(root, Options{Task: query, Match: cfg, Experiment: &ExperimentConfig{Mode: ExperimentB, MaxScoreThreshold: max + 1e-9}}, now)
	if above.Experiment.Decision != "reject" || len(above.Ranked) != 0 {
		t.Fatalf("above boundary must reject: %+v", above.Experiment)
	}
	// Equal scores remain deterministic by path.
	sameRoot := expRoot(t, map[string]string{
		"experience/a.md": "config.yaml",
		"experience/b.md": "config.yaml",
	})
	same := Observe(sameRoot, Options{Task: "config.yaml", Match: matchCfg(t, matchConfigJSON(true, false, false, 16, 0, 0, false, 0, 0, 0, ""))}, now)
	if len(same.Ranked) != 2 || same.Ranked[0] != "experience/a.md#s1" || same.Ranked[1] != "experience/b.md#s1" {
		t.Fatalf("same score order not deterministic: %v", same.Ranked)
	}
	// Generate honors explicit match config too.
	gen, err := Generate(root, Options{Task: query, Match: cfg})
	if err != nil || !strings.Contains(string(gen), "config.yaml cache invalidation") {
		t.Fatalf("Generate match failed: %v\n%s", err, gen)
	}
	// Serialized diagnostics must not include raw query or bodies.
	b, _ := json.Marshal(c.Match)
	for _, secret := range []string{query, "config.yaml cache invalidation", "prefs stay"} {
		if strings.Contains(string(b), secret) {
			t.Fatalf("match diagnostics leaked private text: %s", b)
		}
	}
}
