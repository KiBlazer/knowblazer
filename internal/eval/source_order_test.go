package eval

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

// A shared token admits all five summaries. Only the tool and auto documents have the
// discriminating term. F1 must still see the same original summaries.
func TestSourceOrderCLI(t *testing.T) {
	root, cases, cfg, args := matchEvalFixture(t)
	for _, flag := range [][]string{{"--source-order", "score"}, {"--match-config", cfg, "--source-order", "unknown"}} {
		if code, b, _ := runRaw(t, append(args, flag...)...); code != 2 || len(b) > 0 {
			t.Fatal("invalid policy accepted")
		}
	}
	for _, id := range []string{"1", "2", "3", "4", "5"} {
		put(t, root, "experience/synthesized/"+id+".md", "orbit status manual")
	}
	put(t, root, "experience/tooling/tool.md", "orbit zephyr zephyr command")
	put(t, root, "experience/auto/log.md", "status: \"fresh\"\norbit zephyr zephyr zephyr zephyr")
	put(t, root, "experience/a.md", "unrelated manual")
	if err := os.WriteFile(cases, []byte(`{"id":"S1","topic":"orbit","split":"dev","scenario":"identifier","project":"","query":"orbit zephyr","accept":[{"ref":"experience/tooling/tool.md#s1","evidence":"zephyr command"}],"forbid":["experience/auto/log.md#s1"],"reason":"synthetic"}`+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	args = append(args, "--match-config", cfg)
	base := runRawOK(t, args...)
	if base.Rows[0].Rank != 0 || len(base.Rows[0].Ranked) != 5 {
		t.Fatal("baseline did not reproduce displacement", base.Rows[0].Ranked)
	}
	for _, policy := range []string{"soft50", "soft80", "score"} {
		flags := append(append([]string{}, args...), "--source-order", policy)
		r := runRawOK(t, flags...)
		x := r.Rows[0]
		if !strings.Contains(r.Algorithm, policy) || x.Rank != 1 || !x.Retained || x.ForbiddenRetrieved || !reflect.DeepEqual(x.Candidates, base.Rows[0].Candidates) {
			t.Fatalf("%s: rank=%d top=%v", r.Algorithm, x.Rank, x.Ranked)
		}
		gated := runRawOK(t, append(flags, "--experiment", "B", "--exp-max-score", "28", "--baseline-gate")...)
		if !gated.Rows[0].Rejected {
			t.Fatal("F1 must reject low original scores")
		}
	}
}
