package mcp

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/knowblazer/knowblazer/internal/repo"
)

// newTestRepo builds a memory repo plus a mapped workspace containing
// project memory, so context and status both have something to resolve.
func newTestRepo(t *testing.T) (root string, workspace string) {
	t.Helper()
	root = filepath.Join(t.TempDir(), "memory")
	workspace = filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatalf("mkdir workspace: %v", err)
	}
	if err := repo.Init(root); err != nil {
		t.Fatalf("repo.Init() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "projects", "workspace.md"), []byte("# Workspace\n\nUse smoke tests.\n"), 0o644); err != nil {
		t.Fatalf("write project: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".knowblazer"), 0o755); err != nil {
		t.Fatalf("mkdir .knowblazer: %v", err)
	}
	projectJSON := `{"mappings":[{"path":"` + filepath.ToSlash(workspace) + `","project":"workspace"}]}`
	if err := os.WriteFile(filepath.Join(root, ".knowblazer", "projects.json"), []byte(projectJSON), 0o644); err != nil {
		t.Fatalf("write project map: %v", err)
	}
	return root, workspace
}

func TestServeDefaultToolSurface(t *testing.T) {
	root, workspace := newTestRepo(t)
	if err := os.WriteFile(filepath.Join(workspace, "CLAUDE.md"), []byte("<!-- KNOWBLAZER-CLAUDE-SETUP:START -->\n"), 0o644); err != nil {
		t.Fatalf("write CLAUDE.md: %v", err)
	}

	input := strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}` + "\n" +
			`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n" +
			`{"jsonrpc":"2.0","id":2,"method":"tools/list"}` + "\n" +
			`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"knowblazer_context","arguments":{"task":"deploy","workspace":"` + filepath.ToSlash(workspace) + `"}}}` + "\n" +
			`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"knowblazer_remember","arguments":{"text":"Remember smoke tests","workspace":"` + filepath.ToSlash(workspace) + `"}}}` + "\n" +
			`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"knowblazer_status","arguments":{"workspace":"` + filepath.ToSlash(workspace) + `"}}}` + "\n",
	)

	var output bytes.Buffer
	if err := Serve(root, input, &output); err != nil {
		t.Fatalf("Serve() error = %v", err)
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 5 {
		t.Fatalf("got %d responses: %s", len(lines), output.String())
	}
	checks := []struct {
		line int
		want string
	}{
		{0, "serverInfo"},
		{1, "knowblazer_context"},
		{1, "knowblazer_remember"},
		{2, "Use smoke tests."},
		{3, "fresh"},
		{3, "consolidation"},
		{3, "synthesized"},
		{3, "workspace"},
		{4, "tool not enabled"},
	}
	for _, check := range checks {
		if !strings.Contains(lines[check.line], check.want) {
			t.Fatalf("response line %d missing %q:\n%s", check.line, check.want, output.String())
		}
	}
	for _, hidden := range []string{"knowblazer_status", "knowblazer_search", "knowblazer_capture", "knowblazer_recall", "knowblazer_consolidate"} {
		if strings.Contains(lines[1], hidden) {
			t.Fatalf("default tools/list must not declare %q:\n%s", hidden, lines[1])
		}
	}
}

func TestServeToolsAllExposesOptionalTools(t *testing.T) {
	root, workspace := newTestRepo(t)
	if err := os.WriteFile(filepath.Join(workspace, "AGENTS.md"), []byte("<!-- KNOWBLAZER-CODEX-SETUP:START -->\n"), 0o644); err != nil {
		t.Fatalf("write AGENTS.md: %v", err)
	}
	input := strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}` + "\n" +
			`{"jsonrpc":"2.0","id":2,"method":"tools/list"}` + "\n" +
			`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"knowblazer_status","arguments":{"workspace":"` + filepath.ToSlash(workspace) + `"}}}` + "\n",
	)
	var output bytes.Buffer
	if err := ServeWithOptions(root, input, &output, Options{Tools: []string{"all"}}); err != nil {
		t.Fatalf("ServeWithOptions() error = %v", err)
	}
	lines := strings.Split(strings.TrimSpace(output.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("got %d responses: %s", len(lines), output.String())
	}
	for _, name := range toolOrder {
		if !strings.Contains(lines[1], name) {
			t.Fatalf("tools/list missing %q with --tools all:\n%s", name, lines[1])
		}
	}
	for _, want := range []string{"claude_configured", "configured", "fresh_auto_memories", "project_memory"} {
		if !strings.Contains(lines[2], want) {
			t.Fatalf("status response missing %q:\n%s", want, lines[2])
		}
	}
}

func TestParseTools(t *testing.T) {
	got, err := ParseTools("")
	if err != nil || got != nil {
		t.Fatalf("ParseTools(\"\") = %v, %v; want nil, nil", got, err)
	}
	got, err = ParseTools("knowblazer_context, knowblazer_remember")
	if err != nil || len(got) != 2 {
		t.Fatalf("ParseTools(valid) = %v, %v; want 2 names", got, err)
	}
	if _, err := ParseTools("knowblazer_nope"); err == nil {
		t.Fatal("ParseTools(unknown) must fail")
	}
}

func TestServeRemovedToolIsUnknown(t *testing.T) {
	root, _ := newTestRepo(t)
	for _, name := range []string{"knowblazer_recall", "knowblazer_consolidate"} {
		payload := `{"id":1,"method":"` + name + `","params":{}}` + "\n"
		input := strings.NewReader(payload)
		var output bytes.Buffer
		if err := ServeWithOptions(root, input, &output, Options{Tools: []string{"all"}}); err != nil {
			t.Fatalf("ServeWithOptions() error = %v", err)
		}
		var resp Response
		if err := json.Unmarshal(output.Bytes(), &resp); err != nil {
			t.Fatalf("decode response: %v", err)
		}
		if resp.Error == nil || !strings.Contains(resp.Error.Message, "unknown tool") {
			t.Fatalf("%s should be unknown even with --tools all: %#v", name, resp)
		}
	}
}

func TestServeContextDirectMethod(t *testing.T) {
	root, _ := newTestRepo(t)
	preferencesDir := filepath.Join(root, "profile")
	if err := os.MkdirAll(preferencesDir, 0o755); err != nil {
		t.Fatalf("mkdir profile: %v", err)
	}
	if err := os.WriteFile(filepath.Join(preferencesDir, "preferences.md"), []byte("# Preferences\n\nPrefer tests.\n"), 0o644); err != nil {
		t.Fatalf("write preferences: %v", err)
	}
	input := strings.NewReader(`{"id":1,"method":"knowblazer_context","params":{"task":"test"}}` + "\n")
	var output bytes.Buffer
	if err := Serve(root, input, &output); err != nil {
		t.Fatalf("Serve() error = %v", err)
	}
	var resp Response
	if err := json.Unmarshal(output.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	result, _ := resp.Result.(string)
	if resp.Error != nil || !strings.Contains(result, "Prefer tests.") {
		t.Fatalf("unexpected response: %#v", resp)
	}
}

func TestServeLargePayload(t *testing.T) {
	root := filepath.Join(t.TempDir(), "memory")
	if err := repo.Init(root); err != nil {
		t.Fatalf("repo.Init() error = %v", err)
	}
	largeText := strings.Repeat("A", 100*1024) // 100KB > 64KB default MaxScanTokenSize
	payload := `{"id":1,"method":"knowblazer_remember","params":{"text":"` + largeText + `"}}` + "\n"
	input := strings.NewReader(payload)
	var output bytes.Buffer
	if err := Serve(root, input, &output); err != nil {
		t.Fatalf("Serve() returned error for large payload: %v", err)
	}
	var resp Response
	if err := json.Unmarshal(output.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v, output: %s", err, output.String())
	}
	if resp.Error != nil {
		t.Fatalf("unexpected error response: %#v", resp.Error)
	}
}

func TestServeStatusRecognizesAgentsMD(t *testing.T) {
	root := filepath.Join(t.TempDir(), "memory")
	workspace := filepath.Join(t.TempDir(), "workspace")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatalf("mkdir workspace: %v", err)
	}
	if err := repo.Init(root); err != nil {
		t.Fatalf("repo.Init() error = %v", err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "AGENTS.md"), []byte("<!-- KNOWBLAZER-CODEX-SETUP:START -->\n"), 0o644); err != nil {
		t.Fatalf("write AGENTS.md: %v", err)
	}

	payload := `{"id":1,"method":"knowblazer_status","params":{"workspace":"` + filepath.ToSlash(workspace) + `"}}` + "\n"
	input := strings.NewReader(payload)
	var output bytes.Buffer
	if err := ServeWithOptions(root, input, &output, Options{Tools: []string{"knowblazer_status"}}); err != nil {
		t.Fatalf("ServeWithOptions() error = %v", err)
	}
	var resp Response
	if err := json.Unmarshal(output.Bytes(), &resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	statusMap, ok := resp.Result.(map[string]any)
	if !ok {
		t.Fatalf("Result is not a map: %#v", resp.Result)
	}
	if configured, _ := statusMap["claude_configured"].(bool); !configured {
		t.Fatalf("statusMap[claude_configured] = false, want true when AGENTS.md is configured")
	}
	if configured, _ := statusMap["configured"].(bool); !configured {
		t.Fatalf("statusMap[configured] = false, want true when AGENTS.md is configured")
	}
}
