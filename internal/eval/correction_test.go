package eval

import (
	"strings"
	"testing"
)

func TestExplicitCorrectionsCLI(t *testing.T) {
	_, _, cfg, args := matchEvalFixture(t)
	t.Setenv("KNOWBLAZER_RECALL_TRIAL_JSON", "invalid-but-irrelevant-for-eval")
	for _, flags := range [][]string{
		{"--explicit-corrections"},
		{"--match-config", cfg, "--explicit-corrections"},
		{"--match-config", cfg, "--suppress-superseded", "--source-order", "score", "--explicit-corrections"},
	} {
		if code, b, _ := runRaw(t, append(args, flags...)...); code != 2 || len(b) > 0 {
			t.Fatal("invalid combination accepted")
		}
	}
	r := runRawOK(t, append(args, "--match-config", cfg, "--suppress-superseded", "--explicit-corrections")...)
	if !strings.HasPrefix(r.Algorithm, "P0-05-") || !strings.Contains(r.Algorithm, "correction-v1") {
		t.Fatalf("unknown algorithm: %s", r.Algorithm)
	}
}
