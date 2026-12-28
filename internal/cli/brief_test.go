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

func TestBriefCrossInterface(t *testing.T) {
	t.Setenv("KNOWBLAZER_RECALL_TRIAL_JSON", "")
	root := t.TempDir()
	if err := repo.Init(root); err != nil {
		t.Fatal(err)
	}
	task := "orchid pipeline smoke test"
	if err := os.WriteFile(filepath.Join(root, "experience", "orchid.md"), []byte("---\nproject: atlas\n---\n# "+task+"\n"+task+"\n"+strings.Repeat("蓝", 300)+" afterexcerpt"), 0600); err != nil {
		t.Fatal(err)
	}
	cli := func(flags ...string) string {
		var out, errs bytes.Buffer
		if Run(append([]string{"recall", task, "--repo", root, "--project", "atlas"}, flags...), &out, &errs) != 0 {
			t.Fatal(errs.String())
		}
		return out.String()
	}
	rpc := func(project string, params map[string]any) string {
		params["task"] = task
		params["project"] = project
		b, _ := json.Marshal(map[string]any{"id": 1, "jsonrpc": "2.0", "method": "knowblazer_context", "params": params})
		var output bytes.Buffer
		if e := mcp.Serve(root, bytes.NewReader(b), &output); e != nil {
			t.Fatal(e)
		}
		var r struct {
			Result string
			Error  any
		}
		if e := json.Unmarshal(output.Bytes(), &r); e != nil {
			t.Fatal(e)
		}
		if r.Error != nil {
			return "error"
		}
		return r.Result
	}
	selected := cli("--selective")
	if !strings.Contains(selected, "afterexcerpt") || rpc("atlas", map[string]any{"selective": true}) != selected || rpc("atlas", map[string]any{"selective": "yes"}) != "error" {
		t.Fatal(selected)
	}
	brief := cli("--brief")
	id := regexp.MustCompile(`\[([a-f0-9]{20})\]`).FindStringSubmatch(brief)
	if len(id) != 2 || rpc("atlas", map[string]any{"brief": true}) != brief || strings.Contains(brief, "afterexcerpt") {
		t.Fatal(brief)
	}
	expanded := cli("--evidence", id[1])
	if !strings.Contains(expanded, "afterexcerpt") || expanded != rpc("atlas", map[string]any{"evidence": id[1]}) {
		t.Fatal(expanded)
	}
	if rpc("other", map[string]any{"evidence": id[1]}) != "error" {
		t.Fatal("scope bypass")
	}
	if rpc("atlas", map[string]any{"evidence": ""}) != "error" {
		t.Fatal("blank id returned full pack")
	}
}
