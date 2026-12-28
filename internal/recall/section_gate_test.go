package recall

import (
	"reflect"
	"testing"
)

func TestSectionGateFiltersWithoutReranking(t *testing.T) {
	root := expRoot(t, map[string]string{
		"experience/a.md": "nebula_retry_budget sets the retry limit for connection attempts.",
		"experience/b.md": "nebula runs a daily report.",
		"experience/c.md": "nebula_retry_budget counts every network retry.",
	})
	cfg := matchCfg(t, matchConfigJSON(false, true, false, 0, 40, 0, false, 0, 0, 0, ""))
	opts := Options{Task: "nebula_retry_budget", Match: cfg}
	before := Observe(root, opts, expNow(t))
	if before.Err != nil || len(before.Ranked) != 3 {
		t.Fatalf("precondition %v %v", before.Err, before.Ranked)
	}
	for _, mode := range []string{"strict", "hybrid", "guarded"} {
		cfg.SectionGate = mode
		got := Observe(root, opts, expNow(t))
		if got.Err != nil || !reflect.DeepEqual(before.Candidates, got.Candidates) || got.Match.SectionRemoved != 1 || !reflect.DeepEqual(got.Ranked, before.Ranked[:2]) || !reflect.DeepEqual(got.Display, LongContextReorder(got.Ranked)) {
			t.Fatalf("%s %v %v %v", mode, got.Err, got.Ranked, got.Match)
		}
	}
	opts.Experiment = &ExperimentConfig{Mode: ExperimentB, MaxScoreThreshold: 28}
	if Observe(root, opts, expNow(t)).Err == nil {
		t.Fatal("ambiguous gate accepted")
	}
}

func TestSectionScopeAndLifecycle(t *testing.T) {
	for _, tc := range []struct {
		q, p, b string
		veto    bool
	}{
		{"worker_queue", "alpha", "Project: beta\nworker_queue runs every minute.", true},
		{"worker_queue", "alpha", "Project: alpha\nworker_queue runs every minute.", false},
		{"worker_queue", "", "Project: beta\nworker_queue runs every minute.", false},
		{"worker_queue", "", "Status: superseded\nworker_queue runs every minute.", true},
		{"worker_queue history", "", "Status: superseded\nworker_queue runs every minute.", false},
		{"worker_queue", "", "worker_queue is not deprecated.", false},
		{"worker_queue", "", "worker_queue replaced an obsolete task.", false},
	} {
		_, veto := sectionEvidence(tc.q, tc.p, tc.b)
		if veto != tc.veto {
			t.Errorf("%q veto %v", tc.b, veto)
		}
	}
}
