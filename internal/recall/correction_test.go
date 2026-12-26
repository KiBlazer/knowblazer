package recall

import (
	"strings"
	"testing"
)

func TestExplicitCorrection(t *testing.T) {
	older := "Source: `experience/auto/2025-01-01-101010-note.md`\n\nAtlas gateway cache-v2: the failure was caused by a missing lease."
	newer := "Source: `experience/auto/2025-01-02-101010-note.md`\n\nCorrection to Atlas gateway: The earlier claim that cache-v2 failed because of a missing lease was unsupported."
	q := "Atlas gateway cache-v2 failure"
	for _, tc := range []struct {
		name, query, n, o string
		want              bool
	}{
		{"withdrawn", q, newer, older, true},
		{"history", "历史 " + q, newer, older, false},
		{"different scope", q, newer, strings.Replace(older, "Atlas", "Beacon", 1), false},
		{"different topic", "Atlas gateway cache-v3", newer, older, false},
		{"not later", q, newer, strings.Replace(older, "01-01", "01-03", 1), false},
		{"no provenance", q, newer, "Atlas gateway cache-v2", false},
		{"affirmed", q, strings.Replace(newer, "unsupported", "confirmed", 1), older, false},
		{"unrelated sentence", q, strings.Replace(newer, "was unsupported", "was confirmed. A separate feature was unsupported", 1), older, false},
		{"not retracted", q, strings.Replace(newer, "was unsupported", "was not unsupported", 1), older, false},
		{"zh", "Atlas gateway cache-v2 失败原因", strings.Replace(newer, "Correction to Atlas gateway: The earlier claim that cache-v2 failed because of a missing lease was unsupported.", "更正：Atlas gateway 的 cache-v2 故障此前归因有误。", 1), older, true},
	} {
		if got := corrects(tc.query, tc.n, tc.o); got != tc.want {
			t.Errorf("%s got %t", tc.name, got)
		}
	}
	root := expRoot(t, map[string]string{"experience/synthesized/study.md": "## initial\n" + older + "\n## revised\n" + newer})
	cfg := matchCfg(t, matchConfigJSON(true, false, false, 8, 0, 0, false, 0, 0, 0, ""))
	cfg.SuppressSuperseded = true
	opts := Options{Task: q, Match: cfg}
	before := Observe(root, opts, expNow(t))
	cfg.Corrections = true
	after := Observe(root, opts, expNow(t))
	if len(before.Ranked) != 2 || len(after.Ranked) != 1 || !strings.HasSuffix(after.Ranked[0], "#s2") || after.Match.Corrected != 1 || len(after.Visible) != 1 {
		t.Fatalf("before %v after %v", before.Ranked, after.Ranked)
	}

	expWrite(t, root, "experience/synthesized/study.md", "## initial\n"+older+"\n## revised\n"+newer+"\n## other\n"+strings.Replace(older, "101010", "102010", 1))
	ambiguous := Observe(root, opts, expNow(t))
	if len(ambiguous.Ranked) != 3 {
		t.Fatalf("ambiguous correction must retain all: %v", ambiguous.Ranked)
	}
}
