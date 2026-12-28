package recall

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestBriefAndScopedEvidence(t *testing.T) {
	root := t.TempDir()
	for _, folder := range []string{"experience", "projects", "profile"} {
		if err := os.Mkdir(filepath.Join(root, folder), 0700); err != nil {
			t.Fatal(err)
		}
	}
	put := func(rel, text string) {
		if err := os.WriteFile(filepath.Join(root, rel), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("projects/atlas.md", "must run smoke tests")
	put("profile/preferences.md", "prefer local tools")
	src := "---\nproject: atlas\n---\n# orchid rollout\norchid rollout " + strings.Repeat("蓝", 300) + " detailend"
	put("experience/check.md", src)
	o := Options{Task: "orchid rollout", Project: "atlas", Brief: true, MinScore: .001}
	b, e := Generate(root, o)
	if e != nil || !utf8.Valid(b) || !strings.Contains(string(b), "must run smoke tests") || !strings.Contains(string(b), "prefer local tools") || strings.Contains(string(b), "detailend") {
		t.Fatal(e, string(b))
	}
	id := regexp.MustCompile(`\[([a-f0-9]{20})\]`).FindSubmatch(b)
	if id == nil {
		t.Fatal(string(b))
	}
	o.Brief = false
	o.Evidence = string(id[1])
	full, e := Generate(root, o)
	if e != nil || !strings.Contains(string(full), "detailend") {
		t.Fatal(e, string(full))
	}
	for _, bad := range []Options{{Evidence: o.Evidence, Task: o.Task, Project: "other"}, {Evidence: o.Evidence, Task: "orchid", Project: "atlas"}, {Evidence: "../../file", Task: o.Task, Project: "atlas"}, {Brief: true, Evidence: o.Evidence, Project: "atlas", Task: o.Task}} {
		if p, e := Generate(root, bad); e == nil || len(p) > 0 {
			t.Fatal(bad)
		}
	}
	put("experience/check.md", src+" changed")
	if _, e := Generate(root, o); e == nil {
		t.Fatal("old id accepted")
	}
}
