package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/knowblazer/knowblazer/internal/mcp"
	"github.com/knowblazer/knowblazer/internal/repo"
)

func TestRecordRoundTrip(t *testing.T) {
	t.Setenv("KNOWBLAZER_RECALL_TRIAL_JSON", "")
	t.Setenv("KNOWBLAZER_CAPTURE_STRICT", "")
	root := t.TempDir()
	if err := repo.Init(root); err != nil {
		t.Fatal(err)
	}
	run := func(code int, args ...string) string {
		t.Helper()
		var out, errs bytes.Buffer
		if got := Run(append(args, "--repo", root), &out, &errs); got != code {
			t.Fatalf("exit %d: %s", got, errs.String())
		}
		return out.String()
	}
	rpc := func(method string, params map[string]any, ok bool) string {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
		var out bytes.Buffer
		if err := mcp.Serve(root, bytes.NewReader(b), &out); err != nil {
			t.Fatal(err)
		}
		var r struct {
			Error  any
			Result json.RawMessage
		}
		if err := json.Unmarshal(out.Bytes(), &r); err != nil || (r.Error == nil) != ok {
			t.Fatal(out.String())
		}
		var s string
		if json.Unmarshal(r.Result, &s) == nil {
			return s
		}
		return string(r.Result)
	}
	notes := func() []string {
		paths, err := filepath.Glob(filepath.Join(root, "experience", "auto", "*.md"))
		if err != nil {
			t.Fatal(err)
		}
		var notes []string
		for _, p := range paths {
			if filepath.Base(p) != "README.md" {
				notes = append(notes, p)
			}
		}
		return notes
	}
	for _, args := range [][]string{{"--kind", "failure"}, {"--when", "rollout"}, {"--kind", "verification", "--when", "rollout"}, {"--kind", "decision", "--when", "rollout", "--daily"}, {"--kind", "lesson", "--when", "a\nb"}} {
		run(2, append([]string{"remember", "sample"}, args...)...)
	}
	for _, bad := range []any{true, nil, "", 17, "unknown"} {
		rpc("knowblazer_remember", map[string]any{"text": "sample", "kind": bad, "when": "deploy"}, false)
	}
	if len(notes()) != 0 {
		t.Fatal("invalid record persisted")
	}
	const task = "orchid rollout"
	for n := 0; n < 3; n++ {
		run(0, "remember", "Preserve the staging database", "--kind", "decision", "--when", task, "--verify", "go test ./storage", "--reference", "docs/database.md", "--project", "atlas")
		if n == 0 {
			p := run(0, "recall", task, "--pointer", "--project", "atlas")
			if !strings.Contains(p, "docs/database.md") || strings.Contains(p, "staging database") || strings.Contains(p, "go test") {
				t.Fatal(p)
			}
			if got := rpc("knowblazer_context", map[string]any{"task": task, "pointer": true, "project": "atlas"}, true); got != p {
				t.Fatal(got)
			}
			m := regexp.MustCompile(`\[([a-f0-9]{20})\]`).FindStringSubmatch(p)
			if len(m) != 2 {
				t.Fatal(p)
			}
			expanded := run(0, "recall", task, "--project", "atlas", "--evidence", m[1])
			if !strings.Contains(expanded, "go test ./storage") || !strings.Contains(expanded, "memory_kind: decision") {
				t.Fatal(expanded)
			}
			if other := run(0, "recall", task, "--pointer", "--project", "elsewhere"); strings.Contains(other, m[1]) {
				t.Fatal(other)
			}
		}
	}
	if len(notes()) != 3 {
		t.Fatal(notes())
	}
	for _, f := range notes() {
		data, err := os.ReadFile(f)
		if err != nil || !strings.Contains(string(data), `status: "fresh"`) {
			t.Fatal(err, string(data))
		}
	}
	if p := run(0, "recall", task, "--pointer", "--project", "atlas"); strings.Contains(p, "docs/database.md") {
		t.Fatal("ambiguous pointer", p)
	}
	rpc("knowblazer_remember", map[string]any{"kind": "verification", "when": "tulip migration", "verify": "go test ./schema", "text": "Verify schema version", "project": "atlas"}, true)
	if p := run(0, "recall", "tulip migration", "--selective", "--project", "atlas"); !strings.Contains(p, "Verify: go test ./schema") {
		t.Fatal(p)
	}
	rpc("knowblazer_context", map[string]any{"task": task, "pointer": "yes"}, false)
	rpc("knowblazer_context", map[string]any{"task": task, "pointer": true, "brief": true}, false)
}
