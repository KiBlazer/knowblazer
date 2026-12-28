package recall

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSelectiveDelivery(t *testing.T) {
	root := t.TempDir()
	put := func(rel, body string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	o := Options{Task: "orchid rollout", Project: "atlas", Selective: true}
	get := func() string {
		p, err := Generate(root, o)
		if err != nil || len(p) > MaxPackBytes {
			t.Fatal(err, len(p))
		}
		return string(p)
	}
	put("experience/foreign.md", "---\nproject: other\n---\norchid rollout")
	put("experience/expired.md", "---\nstatus: revoked\n---\norchid rollout")
	put("experience/local.md", "---\ntopic: orchid\n---\n# orchid rollout\nrollout\nSource: orchid rollout")
	if got := get(); got != "" {
		t.Fatal(got)
	}
	put("profile/preferences.md", "offline only")
	put("profile/decision-principles.md", "review patches")
	put("projects/atlas.md", "run smoke")
	required := get()
	for _, want := range []string{"offline only", "review patches", "run smoke"} {
		if !strings.Contains(required, want) {
			t.Fatal(required)
		}
	}
	put("experience/local.md", "orchid rollout "+strings.Repeat("蓝", 300)+" endcheck")
	if got := get(); !strings.Contains(got, "endcheck") || !strings.HasPrefix(got, required) {
		t.Fatal(got)
	}
	put("experience/tie.md", "orchid rollout alternate")
	if get() != required {
		t.Fatal("ambiguous evidence")
	}
	put("experience/tie.md", "orchid")
	put("experience/local.md", "orchid rollout "+strings.Repeat("蓝", 1500))
	if get() != required {
		t.Fatal("oversized evidence")
	}
	o.Task = "部署 回滚"
	put("experience/local.md", "部署失败时回滚至上个版本")
	if !strings.Contains(get(), "上个版本") {
		t.Fatal(get())
	}
	for _, bad := range []Options{{Brief: true}, {Explain: true}, {Evidence: "invalid"}} {
		bad.Task = o.Task
		bad.Selective = true
		if p, err := Generate(root, bad); err == nil || len(p) > 0 {
			t.Fatal(bad)
		}
	}
}

func TestSelectiveCombinedBudget(t *testing.T) {
	tr := newTrace(time.Time{})
	tr.Ranked = []string{"scope"}
	tr.sections["scope"] = traceSection{body: "orchid rollout", content: strings.Repeat("x", 3072)}
	p, err := briefPack(Options{Selective: true, Task: "orchid rollout"}, tr, []string{strings.Repeat("a", MaxPackBytes-2048)})
	if err != nil || len(p) > MaxPackBytes || strings.Contains(string(p), "Reference only") {
		t.Fatal(err, len(p))
	}
}

func TestPointerScopeAndRequiredContext(t *testing.T) {
	root := t.TempDir()
	for _, dir := range []string{"experience", "profile"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "profile", "preferences.md"), []byte("offline only"), 0600); err != nil {
		t.Fatal(err)
	}
	options := Options{Task: "orchid rollout", Pointer: true}
	check := func(label string) string {
		t.Helper()
		note := "---\nmemory_kind: decision\n---\n# Deployment\nWhen: orchid rollout\nDecision: internal detail\nReference: " + label + "\n"
		if err := os.WriteFile(filepath.Join(root, "experience", "choice.md"), []byte(note), 0600); err != nil {
			t.Fatal(err)
		}
		packet, err := Generate(root, options)
		if err != nil || !strings.Contains(string(packet), "offline only") || strings.Contains(string(packet), "internal detail") {
			t.Fatal(err, string(packet))
		}
		return string(packet)
	}
	if s := check(strings.Repeat("x", 181)); strings.Contains(s, "Reference:") || !strings.Contains(s, "Unverified") {
		t.Fatal(s)
	}
	options.Task = "decision reference"
	if s := check("source.md"); strings.Contains(s, "Unverified") {
		t.Fatal("matched field labels", s)
	}
	options.Task = "orchid rollout"
	options.Selective = true
	if packet, err := Generate(root, options); err == nil || len(packet) != 0 {
		t.Fatal("combined modes accepted")
	}
}
