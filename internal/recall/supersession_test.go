package recall

import (
	"strings"
	"testing"
)

func TestSupersededBy(t *testing.T) {
	older := "Source: `experience/auto/2024-05-01-090000-memory.md`\n\nAtlas compression uses fast codec.\n"
	newer := "Source: `experience/auto/2024-05-02-101010-memory.md`\n\nAtlas compression supersedes prior guidance: use slow codec, not fast codec.\n"
	cases := []struct {
		name               string
		query, latest, old string
		want               bool
	}{
		{"true", "Atlas fast codec", newer, older, true},
		{"newer earlier", "fast codec", newer, strings.Replace(older, "05-01", "05-03", 1), false},
		{"equal time", "fast codec", newer, strings.Replace(older, "05-01-090000", "05-02-101010", 1), false},
		{"no time", "fast codec", "Source: `experience/auto/2024-05-02-memory.md`\n\nAtlas compression supersedes prior guidance: use slow codec, not fast codec.\n", older, false},
		{"diff project", "fast codec", "Source: `experience/auto/2024-05-02-101010-memory.md`\n\nBeacon compression supersedes prior guidance: use slow codec, not fast codec.\n", older, false},
		{"no supersedes", "fast codec", "Source: `experience/auto/2024-05-02-101010-memory.md`\n\nAtlas uses not fast codec.\n", older, false},
		{"old negated", "fast codec", newer, "Source: `experience/auto/2024-05-01-090000-memory.md`\n\nAtlas does not use fast codec.\n", false},
		{"different scope", "fast codec", newer, strings.Replace(older, "compression", "transport", 1), false},
		{"historical request", "以前使用 fast codec 吗", newer, older, false},
		{"invalid timestamp", "fast codec", strings.Replace(newer, "05-02", "02-31", 1), older, false},
		{"separate negative clause", "fast codec", newer, strings.Replace(older, "codec.", "codec, but archives do not use compression.", 1), true},
		{"same negative clause", "fast codec", newer, strings.Replace(older, "uses fast codec.", "must not use fast codec.", 1), false},
		{"no replacement", "fast codec", strings.Replace(newer, "supersedes", "never supersedes", 1), older, false},
		{"irrelevant query", "slow path", newer, older, false},
		{"word boundary", "breakfast codec", newer, older, false},
	}
	for _, c := range cases {
		if got := supersededBy(c.query, c.latest, c.old); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestSupersessionOnlyRemovesOlderSiblings(t *testing.T) {
	old := "Source: `experience/auto/2024-05-01-090000-memory.md`\n\nAtlas compression uses fast codec."
	latest := "Source: `experience/auto/2024-05-02-090000-memory.md`\n\nAtlas compression supersedes previous rules: use slow codec, not fast codec."
	root := expRoot(t, map[string]string{
		"experience/synthesized/news.md":      "## update\n" + latest + "\n## before\n" + old,
		"experience/synthesized/elsewhere.md": old,
	})
	cfg := matchCfg(t, matchConfigJSON(true, false, false, 8, 0, 0, false, 0, 0, 0, ""))
	opts := Options{Task: "Atlas compression slow codec supersedes previous rules fast codec", Match: cfg}
	plain := Observe(root, opts, expNow(t))
	cfg.SuppressSuperseded = true
	got := Observe(root, opts, expNow(t))
	if plain.Err != nil || got.Err != nil || len(plain.Ranked) != 3 || len(got.Ranked) != 2 || got.Match.Suppressed != 1 ||
		got.Ranked[0] != plain.Ranked[0] || !strings.Contains(got.Ranked[1], "elsewhere") || len(got.Visible) != 2 || len(got.Candidates) != 3 {
		t.Fatalf("original=%v filtered=%v", plain.Ranked, got.Ranked)
	}
	opts.Task = "历史 " + opts.Task
	if history := Observe(root, opts, expNow(t)); len(history.Ranked) != 3 {
		t.Fatalf("lost historical context: %v", history.Ranked)
	}
}
