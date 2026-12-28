package eval

import (
	"strings"
	"testing"
)

func TestDualGateCLI(t *testing.T) {
	_, _, cfg, args := matchEvalFixture(t)
	for _, flags := range [][]string{{"--baseline-gate"}, {"--suppress-superseded"}, {"--match-config", cfg, "--baseline-gate"}} {
		if code, stdout, _ := runRaw(t, append(args, flags...)...); code != 2 || len(stdout) > 0 {
			t.Fatalf("accepted %v", flags)
		}
	}
	// The compound can be retrieved by expansion but the original pool is empty.
	r := runRawOK(t, append(args, "--match-config", cfg, "--experiment", "B", "--exp-max-score", "28", "--baseline-gate", "--suppress-superseded")...)
	if !strings.Contains(r.Algorithm, "F1") || !strings.Contains(r.Algorithm, "supersession") || !r.Rows[0].Rejected {
		t.Fatal(r.Algorithm, r.Rows[0].Ranked)
	}
}

func TestSupportGateCLI(t *testing.T) {
	_, _, cfg, args := matchEvalFixture(t)
	for _, flags := range [][]string{{"--support-gate"}, {"--match-config", cfg, "--support-gate"}, {"--match-config", cfg, "--support-gate", "--baseline-gate"}} {
		if code, stdout, _ := runRaw(t, append(args, flags...)...); code != 2 || len(stdout) != 0 {
			t.Fatal(flags)
		}
	}
	flags := append(args, "--match-config", cfg, "--experiment", "B", "--exp-max-score", "28", "--baseline-gate")
	old := runRawOK(t, flags...)
	next := runRawOK(t, append(flags, "--support-gate")...)
	if old.Algorithm == next.Algorithm || !strings.Contains(next.Algorithm, "support-v3") {
		t.Fatal(next.Algorithm)
	}
}
