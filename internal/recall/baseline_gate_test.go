package recall

import (
	"reflect"
	"testing"
)

func TestBaselineGatePool(t *testing.T) {
	pool := []baselineEntry{
		{path: "b", priority: 1, score: 5},
		{path: "a", priority: 1, score: 5},
		{path: "high", priority: 2, score: 100},
		{path: "first", priority: 0, score: 1},
	}
	original := append([]baselineEntry(nil), pool...)
	got := baselineGatePool(pool, 2)
	want := []experimentCandidate{{path: "first", score: 1}, {path: "a", score: 5}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
	if !reflect.DeepEqual(pool, original) {
		t.Fatalf("input mutated: %#v", pool)
	}
	if got := baselineGatePool(nil, 1); len(got) != 0 {
		t.Fatalf("empty pool: %#v", got)
	}
	if got := baselineGatePool(pool, 0); got != nil {
		t.Fatalf("limit 0: %#v", got)
	}
	if got := baselineGatePool(pool, -1); got != nil {
		t.Fatalf("limit -1: %#v", got)
	}
}

func TestBaselineGateIgnoresExpandedScores(t *testing.T) {
	root := expRoot(t, map[string]string{"experience/synthesized/a.md": "HTTP_Server enabled"})
	cfg := matchCfg(t, matchConfigJSON(false, true, false, 0, 40, 0, false, 0, 0, 0, ""))
	opts := Options{Task: "HTTPServer enabled", Match: cfg, Experiment: &ExperimentConfig{Mode: ExperimentB, MaxScoreThreshold: 28}}
	matched := Observe(root, opts, expNow(t))
	cfg.BaselineGate = true
	dual := Observe(root, opts, expNow(t))
	opts.Match = nil
	original := Observe(root, opts, expNow(t))
	if matched.Err != nil || dual.Err != nil || len(matched.Ranked) != 1 || len(dual.Ranked) != 0 || dual.Experiment.MaxScore != original.Experiment.MaxScore || !reflect.DeepEqual(dual.Candidates, matched.Candidates) {
		t.Fatalf("matched %v, dual %v, original %v", matched.Experiment, dual.Experiment, original.Experiment)
	}
}
