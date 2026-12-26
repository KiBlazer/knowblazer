package recall

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const expDate = "2026-12-26T12:00:00+08:00"

func expNow(t *testing.T) time.Time {
	t.Helper()
	now, err := time.Parse(time.RFC3339, expDate)
	if err != nil {
		t.Fatal(err)
	}
	return now
}

func expWrite(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func expRoot(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for rel, body := range files {
		expWrite(t, root, rel, body)
	}
	return root
}

func cfgC() *ExperimentConfig {
	return &ExperimentConfig{Mode: ExperimentC, AnchorMin: 2, AnchorCoverage: 0.5}
}

func TestExperimentCRejectsGenericChineseFalsePositiveAndPreservesContext(t *testing.T) {
	root := expRoot(t, map[string]string{
		"profile/preferences.md": "Prefer explicit deployment checks.",
		"projects/alpha.md":      "Project alpha context stays visible.",
		"daily/2026-12-26.md":    "Today daily note stays visible.",
		"experience/noise.md":    "## 排查\n排查文件兼容权限失败查询优化",
	})
	now := expNow(t)
	query := "Redis Cluster 槽迁移超时怎么排查？"
	base := Observe(root, Options{Task: query, Project: "alpha"}, now)
	if len(base.Ranked) == 0 || !bytes.Contains(base.Pack, []byte("排查文件兼容权限失败查询优化")) {
		t.Fatalf("synthetic fixture did not reproduce generic-word false positive: %+v", base.Ranked)
	}
	exp := Observe(root, Options{Task: query, Project: "alpha", Experiment: cfgC()}, now)
	if exp.Experiment == nil || exp.Experiment.Decision != "reject" || exp.Experiment.Reason != "anchor_coverage_below_threshold" {
		t.Fatalf("expected reject decision, got %+v", exp.Experiment)
	}
	if exp.Experiment.RawSelected != len(base.Ranked) || exp.Experiment.AnchorCount != 2 || exp.Experiment.AnchorsMatched != 0 || exp.Experiment.AnchorCoverage != 0 {
		t.Fatalf("unexpected diagnostics: %+v", exp.Experiment)
	}
	if len(exp.Ranked) != 0 || len(exp.Display) != 0 || len(exp.Visible) != 0 {
		t.Fatalf("rejected recall must have empty ranked/display/visible: %+v", exp)
	}
	text := string(exp.Pack)
	for _, want := range []string{"Prefer explicit deployment checks.", "Project alpha context stays visible.", "Today daily note stays visible.", "_No matching memory found._"} {
		if !strings.Contains(text, want) {
			t.Fatalf("context missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "排查文件兼容权限失败查询优化") {
		t.Fatalf("rejected experience body still visible:\n%s", text)
	}
	if strings.Contains(text, "anchor_coverage") || strings.Contains(text, "Decision") {
		t.Fatalf("experiment diagnostics leaked into pack:\n%s", text)
	}
	if len(exp.Candidates) != len(base.Candidates) {
		t.Fatalf("candidate scoring changed")
	}
	for ref, a := range base.Candidates {
		b, ok := exp.Candidates[ref]
		if !ok || a.Score != b.Score || a.Priority != b.Priority || a.Admitted != b.Admitted {
			t.Fatalf("candidate changed for %s: %+v vs %+v", ref, a, b)
		}
	}
}

func TestExperimentCProtectsPositiveQueries(t *testing.T) {
	now := expNow(t)
	cases := []struct {
		name  string
		files map[string]string
		query string
		check func(t *testing.T, base, exp *Trace)
	}{
		{
			name:  "pure chinese short query unavailable",
			files: map[string]string{"experience/a.md": "微信小程序主包超限排查记录"},
			query: "主包超限怎么排查",
			check: func(t *testing.T, base, exp *Trace) {
				if !exp.Experiment.AnchorUnavailable || exp.Experiment.AnchorCount != 0 || exp.Experiment.Decision != "retain" || exp.Experiment.Reason != "anchors_unavailable" {
					t.Fatalf("unexpected diagnostics: %+v", exp.Experiment)
				}
			},
		},
		{
			name:  "single anchor missing is protected",
			files: map[string]string{"experience/a.md": "Cluster 迁移超时排查记录"},
			query: "Redis 迁移超时怎么排查",
			check: func(t *testing.T, base, exp *Trace) {
				if exp.Experiment.AnchorCount != 1 || !exp.Experiment.AnchorUnavailable || exp.Experiment.Decision != "retain" {
					t.Fatalf("unexpected diagnostics: %+v", exp.Experiment)
				}
			},
		},
		{
			name:  "two anchors one missing is protected",
			files: map[string]string{"experience/a.md": "Cluster 迁移超时排查记录"},
			query: "Redis Cluster 迁移超时怎么排查",
			check: func(t *testing.T, base, exp *Trace) {
				if exp.Experiment.AnchorCount != 2 || exp.Experiment.AnchorsMatched != 1 || exp.Experiment.AnchorCoverage != 0.5 || exp.Experiment.Decision != "retain" || exp.Experiment.Reason != "single_missing_protected" {
					t.Fatalf("unexpected diagnostics: %+v", exp.Experiment)
				}
			},
		},
		{
			name:  "case and version full match",
			files: map[string]string{"experience/a.md": "mysql 5.6.50 packoptions.ignore 初始化私有目录"},
			query: "MySQL 5.6.50 PackOptions.Ignore 初始化私有目录",
			check: func(t *testing.T, base, exp *Trace) {
				if exp.Experiment.AnchorCount != 3 || exp.Experiment.AnchorsMatched != 3 || exp.Experiment.Decision != "retain" {
					t.Fatalf("unexpected diagnostics: %+v", exp.Experiment)
				}
				for _, a := range exp.Experiment.Anchors {
					if !a.Matched || (!a.FullBody && !a.SplitBody) {
						t.Fatalf("anchor not matched case-insensitively: %+v", a)
					}
				}
			},
		},
		{
			name:  "punctuation technical anchor full hit",
			files: map[string]string{"experience/a.md": "ShopCart::create_order wallet 零现金全钱包分支汇总未扣修复"},
			query: "ShopCart::create_order wallet 零现金全钱包分支汇总未扣修复",
			check: func(t *testing.T, base, exp *Trace) {
				if exp.Experiment.Decision != "retain" {
					t.Fatalf("unexpected diagnostics: %+v", exp.Experiment)
				}
				found := false
				for _, a := range exp.Experiment.Anchors {
					if a.Anchor == "shopcart::create_order" {
						found = true
						if !a.FullBody || a.FullPath || !a.Matched || len(a.Components) < 3 {
							t.Fatalf("expected full body hit with components: %+v", a)
						}
					}
				}
				if !found {
					t.Fatalf("punctuation anchor missing: %+v", exp.Experiment.Anchors)
				}
			},
		},
		{
			name:  "punctuation technical anchor split hit",
			files: map[string]string{"experience/a.md": "ShopCart create order wallet 零现金全钱包分支汇总未扣修复"},
			query: "ShopCart::create_order wallet 零现金全钱包分支汇总未扣修复",
			check: func(t *testing.T, base, exp *Trace) {
				if exp.Experiment.Decision != "retain" {
					t.Fatalf("unexpected diagnostics: %+v", exp.Experiment)
				}
				for _, a := range exp.Experiment.Anchors {
					if a.Anchor == "shopcart::create_order" {
						if a.FullBody || !a.SplitBody || !a.Matched {
							t.Fatalf("expected split body hit only: %+v", a)
						}
					}
				}
			},
		},
		{
			name:  "delimiter spelling variant matches split",
			files: map[string]string{"experience/a.md": "stockout order query trade php total count 分页后续页数据处理"},
			query: "stockout_order_query_trade.php total_count 分页后续页数据处理",
			check: func(t *testing.T, base, exp *Trace) {
				if exp.Experiment.AnchorCount != 2 || exp.Experiment.AnchorsMatched != 2 || exp.Experiment.Decision != "retain" {
					t.Fatalf("unexpected diagnostics: %+v", exp.Experiment)
				}
				for _, a := range exp.Experiment.Anchors {
					if a.FullBody || !a.SplitBody || !a.Matched {
						t.Fatalf("expected split match for delimiter variant: %+v", a)
					}
				}
			},
		},
		{
			name:  "path hit distinguished from body hit",
			files: map[string]string{"experience/redis-cluster.md": "迁移超时排查记录"},
			query: "Redis Cluster 迁移超时怎么排查",
			check: func(t *testing.T, base, exp *Trace) {
				if exp.Experiment.AnchorCount != 2 || exp.Experiment.AnchorsMatched != 2 || exp.Experiment.Decision != "retain" {
					t.Fatalf("unexpected diagnostics: %+v", exp.Experiment)
				}
				for _, a := range exp.Experiment.Anchors {
					if !a.FullPath || a.FullBody || !a.Matched {
						t.Fatalf("expected path-only hit: %+v", a)
					}
				}
				if exp.Experiment.FullPathHits != 2 || exp.Experiment.FullBodyHits != 0 {
					t.Fatalf("aggregate hit diagnostics wrong: %+v", exp.Experiment)
				}
			},
		},
		{
			name:  "english source matches technical anchors",
			files: map[string]string{"experience/en.md": "CreateDocument supports bindings and display; CreateRoom records sessions."},
			query: "如何验证 CreateDocument 绑定展示能力以及 CreateRoom 录制回放能力",
			check: func(t *testing.T, base, exp *Trace) {
				if len(base.Ranked) == 0 || exp.Experiment.AnchorCount != 2 || exp.Experiment.AnchorsMatched != 2 || exp.Experiment.Decision != "retain" {
					t.Fatalf("unexpected diagnostics: base=%+v exp=%+v", base.Ranked, exp.Experiment)
				}
			},
		},
		{
			name:  "misspelling missing one anchor is protected",
			files: map[string]string{"experience/a.md": "terraform state 文件锁冲突解除记录"},
			query: "terrafrom state 文件锁冲突怎么解除",
			check: func(t *testing.T, base, exp *Trace) {
				if exp.Experiment.AnchorCount != 2 || exp.Experiment.AnchorsMatched != 1 || exp.Experiment.Decision != "retain" {
					t.Fatalf("unexpected diagnostics: %+v", exp.Experiment)
				}
			},
		},
		{
			name: "same score deterministic retain",
			files: map[string]string{
				"experience/a.md": "Cluster 迁移超时排查记录",
				"experience/b.md": "Cluster 迁移超时排查记录",
			},
			query: "Redis Cluster 迁移超时怎么排查",
			check: func(t *testing.T, base, exp *Trace) {
				if exp.Experiment.Decision != "retain" {
					t.Fatalf("unexpected diagnostics: %+v", exp.Experiment)
				}
				if fmt.Sprint(base.Ranked) != fmt.Sprint(exp.Ranked) || fmt.Sprint(base.Display) != fmt.Sprint(exp.Display) {
					t.Fatalf("same-score order changed: base=%v/%v exp=%v/%v", base.Ranked, base.Display, exp.Ranked, exp.Display)
				}
			},
		},
		{
			name:  "legal short english query single anchor unavailable",
			files: map[string]string{"experience/a.md": "orbit cache revision"},
			query: "orbit",
			check: func(t *testing.T, base, exp *Trace) {
				if exp.Experiment.AnchorCount != 1 || !exp.Experiment.AnchorUnavailable || exp.Experiment.Decision != "retain" {
					t.Fatalf("unexpected diagnostics: %+v", exp.Experiment)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := expRoot(t, tc.files)
			base := Observe(root, Options{Task: tc.query}, now)
			if len(base.Ranked) == 0 {
				t.Fatalf("positive fixture did not match: %+v", base.Experiment)
			}
			exp := Observe(root, Options{Task: tc.query, Experiment: cfgC()}, now)
			if exp.Experiment == nil {
				t.Fatal("missing experiment diagnostics")
			}
			if !bytes.Equal(base.Pack, exp.Pack) {
				t.Fatalf("retained pack changed:\nBASE:\n%s\nEXP:\n%s", base.Pack, exp.Pack)
			}
			if fmt.Sprint(base.Ranked) != fmt.Sprint(exp.Ranked) || fmt.Sprint(base.Display) != fmt.Sprint(exp.Display) {
				t.Fatalf("retained ranking changed")
			}
			tc.check(t, base, exp)
		})
	}
}

func TestExperimentThresholdBoundaryAndEmptyCandidates(t *testing.T) {
	now := expNow(t)
	root := expRoot(t, map[string]string{"experience/a.md": "Cluster 迁移超时排查记录"})
	exp := Observe(root, Options{Task: "Redis Cluster 迁移超时怎么排查", Experiment: cfgC()}, now)
	if exp.Experiment.AnchorCoverage != 0.5 || exp.Experiment.Decision != "retain" {
		t.Fatalf("coverage equal to threshold must retain: %+v", exp.Experiment)
	}
	// No admitted candidate: preserve the original empty result.
	root2 := expRoot(t, map[string]string{"experience/a.md": "printer driver configuration"})
	base := Observe(root2, Options{Task: "zzzzunknown"}, now)
	if len(base.Ranked) != 0 {
		t.Fatalf("expected empty baseline: %v", base.Ranked)
	}
	empty := Observe(root2, Options{Task: "zzzzunknown", Experiment: cfgC()}, now)
	if empty.Experiment.Decision != "empty" || empty.Experiment.Reason != "raw_empty" || !bytes.Equal(base.Pack, empty.Pack) {
		t.Fatalf("empty baseline not preserved: %+v", empty.Experiment)
	}
}

func TestExperimentBScoreGateUsesMaxAndBoundary(t *testing.T) {
	now := expNow(t)
	root := expRoot(t, map[string]string{
		"experience/synthesized/a.md": "alpha",
		"experience/normal/b.md":      "alpha beta beta beta beta beta",
	})
	base := Observe(root, Options{Task: "alpha beta"}, now)
	if len(base.Ranked) < 2 {
		t.Fatalf("expected two admitted candidates: %+v", base.Ranked)
	}
	var first, max float64 = -1, -1
	for i, ref := range base.Ranked {
		c := base.Candidates[ref]
		if i == 0 {
			first = c.Score
		}
		if c.Score > max {
			max = c.Score
		}
	}
	if !(max > first) {
		t.Fatalf("fixture did not expose first/max score difference: first=%v max=%v", first, max)
	}
	exp := Observe(root, Options{Task: "alpha beta", Experiment: &ExperimentConfig{Mode: ExperimentB, MaxScoreThreshold: (first + max) / 2}}, now)
	if exp.Experiment.Decision != "retain" || exp.Experiment.FirstScore != first || exp.Experiment.MaxScore != max {
		t.Fatalf("B must compare max score, not first score: %+v", exp.Experiment)
	}
	atBoundary := Observe(root, Options{Task: "alpha beta", Experiment: &ExperimentConfig{Mode: ExperimentB, MaxScoreThreshold: max}}, now)
	if atBoundary.Experiment.Decision != "retain" {
		t.Fatalf("score equal to threshold must retain: %+v", atBoundary.Experiment)
	}
	rejected := Observe(root, Options{Task: "alpha beta", Experiment: &ExperimentConfig{Mode: ExperimentB, MaxScoreThreshold: max + 1e-9}}, now)
	if rejected.Experiment.Decision != "reject" || rejected.Experiment.Reason != "max_score_below_threshold" || len(rejected.Ranked) != 0 {
		t.Fatalf("expected score gate rejection: %+v", rejected.Experiment)
	}
}

func TestExperimentDCommonTermCoverageAndSingleMissingProtection(t *testing.T) {
	now := expNow(t)
	files := map[string]string{}
	for i := 0; i < 6; i++ {
		body := "commonword commonword commonword commonword commonword short"
		if i == 0 {
			body += " rareq1"
		}
		files[fmt.Sprintf("experience/common-%d.md", i)] = body
	}
	files["experience/auto/rare-long.md"] = "---\nstatus: \"fresh\"\n---\nrareq2 rareq3 " + strings.Repeat("dilute filler ", 4000)
	root := expRoot(t, files)
	dCfg := &ExperimentConfig{Mode: ExperimentD, CommonDFFraction: 0.4, EffectiveMin: 2, EffectiveCoverage: 0.5}
	base := Observe(root, Options{Task: "commonword rareq2"}, now)
	// This query has only one effective term (rareq2) because commonword is common.
	if len(base.Ranked) == 0 {
		t.Fatalf("fixture did not retrieve common docs")
	}
	unavailable := Observe(root, Options{Task: "commonword rareq2", Experiment: dCfg}, now)
	if !unavailable.Experiment.EffectiveUnavailable || unavailable.Experiment.Decision != "retain" {
		t.Fatalf("one effective term should be unavailable: %+v", unavailable.Experiment)
	}
	rej := Observe(root, Options{Task: "commonword rareq2 rareq3", Experiment: &ExperimentConfig{Mode: ExperimentD, CommonDFFraction: 0.4, EffectiveMin: 2, EffectiveCoverage: 0.9}}, now)
	if rej.Experiment.Decision != "reject" || rej.Experiment.Reason != "effective_coverage_below_threshold" || rej.Experiment.EffectiveCoverage >= 0.9 {
		t.Fatalf("expected effective coverage rejection: %+v", rej.Experiment)
	}
	if len(rej.Ranked) != 0 {
		t.Fatalf("rejected D must clear ranked")
	}
	// Match one effective term, miss one: single missing is protected.
	single := Observe(root, Options{Task: "commonword rareq1 rareq2", Experiment: &ExperimentConfig{Mode: ExperimentD, CommonDFFraction: 0.4, EffectiveMin: 2, EffectiveCoverage: 0.99}}, now)
	if single.Experiment.EffectiveMatched != 1 || single.Experiment.EffectiveTerms < 2 || single.Experiment.Decision != "retain" || single.Experiment.Reason != "single_effective_missing_protected" {
		t.Fatalf("expected single-missing protection: %+v", single.Experiment)
	}
}

func TestExperimentECombinesByORAndAND(t *testing.T) {
	now := expNow(t)
	root := expRoot(t, map[string]string{"experience/noise.md": "排查文件兼容权限失败查询优化"})
	query := "Redis Cluster 槽迁移超时怎么排查？"
	orCfg := &ExperimentConfig{Mode: ExperimentE, Combine: "or", AnchorMin: 2, AnchorCoverage: 0.5, CommonDFFraction: 0.2, EffectiveMin: 2, EffectiveCoverage: 0.5}
	or := Observe(root, Options{Task: query, Experiment: orCfg}, now)
	if or.Experiment.Decision != "reject" {
		t.Fatalf("OR should reject when C rejects: %+v", or.Experiment)
	}
	andCfg := *orCfg
	andCfg.Combine = "and"
	and := Observe(root, Options{Task: query, Experiment: &andCfg}, now)
	if and.Experiment.Decision != "retain" {
		t.Fatalf("AND must require both gates: %+v", and.Experiment)
	}
}

func TestExperimentOffAndRetainedPackBytesStable(t *testing.T) {
	now := expNow(t)
	root := expRoot(t, map[string]string{
		"profile/preferences.md": "prefs",
		"experience/a.md":        "## Long\n" + strings.Repeat("微信小程序主包超限排查 ", 1000),
		"daily/2026-12-26.md":    "daily",
	})
	query := "主包超限怎么排查"
	base := Observe(root, Options{Task: query}, now)
	off := Observe(root, Options{Task: query, Experiment: &ExperimentConfig{}}, now)
	if !bytes.Equal(base.Pack, off.Pack) || fmt.Sprint(base.Ranked) != fmt.Sprint(off.Ranked) || fmt.Sprint(base.Display) != fmt.Sprint(off.Display) || off.Experiment != nil {
		t.Fatalf("empty experiment config changed behavior")
	}
	gen, err := Generate(root, Options{Task: query})
	if err != nil {
		t.Fatal(err)
	}
	genOff, err := Generate(root, Options{Task: query, Experiment: &ExperimentConfig{Mode: ExperimentMode("")}})
	if err != nil || !bytes.Equal(gen, genOff) {
		t.Fatalf("Generate off changed: %v", err)
	}
	retained := Observe(root, Options{Task: query, Experiment: cfgC()}, now)
	if retained.Experiment.Decision != "retain" || !bytes.Equal(base.Pack, retained.Pack) {
		t.Fatalf("retained pack changed")
	}
	if retained.PackClipped != base.PackClipped || fmt.Sprint(retained.Clipped) != fmt.Sprint(base.Clipped) {
		t.Fatalf("clipping changed on retain")
	}
	// Generate itself must honor an explicit experiment without requiring Observe.
	noiseRoot := expRoot(t, map[string]string{
		"profile/preferences.md": "prefs stay",
		"experience/noise.md":    "排查文件兼容权限失败查询优化",
	})
	genRejected, err := Generate(noiseRoot, Options{Task: "Redis Cluster 槽迁移超时怎么排查？", Experiment: cfgC()})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(genRejected), "排查文件兼容权限失败查询优化") || !strings.Contains(string(genRejected), "prefs stay") || !strings.Contains(string(genRejected), "_No matching memory found._") {
		t.Fatalf("Generate did not apply explicit experiment:\n%s", genRejected)
	}
}
