package mcp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/knowblazer/knowblazer/internal/capture"
	"github.com/knowblazer/knowblazer/internal/consolidate"
	"github.com/knowblazer/knowblazer/internal/daily"
	"github.com/knowblazer/knowblazer/internal/index"
	"github.com/knowblazer/knowblazer/internal/projectmap"
	"github.com/knowblazer/knowblazer/internal/recall"
	"github.com/knowblazer/knowblazer/internal/review"
	"github.com/knowblazer/knowblazer/internal/scan"
)

type Request struct {
	JSONRPC string         `json:"jsonrpc,omitempty"`
	ID      any            `json:"id,omitempty"`
	Method  string         `json:"method"`
	Params  map[string]any `json:"params,omitempty"`
}

type Error struct {
	Code    int64  `json:"code"`
	Message string `json:"message"`
}

type Response struct {
	JSONRPC string `json:"jsonrpc,omitempty"`
	ID      any    `json:"id,omitempty"`
	Result  any    `json:"result,omitempty"`
	Error   *Error `json:"error,omitempty"`
}

// defaultTools is the minimal MCP surface. Anything else must be opted in
// with --tools / KNOWBLAZER_MCP_TOOLS so clients only pay schema tokens for
// tools they actually use.
var defaultTools = []string{"knowblazer_context", "knowblazer_remember"}

// toolOrder is the stable declaration order in tools/list.
var toolOrder = []string{
	"knowblazer_context",
	"knowblazer_remember",
	"knowblazer_status",
	"knowblazer_search",
	"knowblazer_capture",
}

type Options struct {
	// Tools is an allowlist of tool names, comma-separated entries accepted.
	// Empty means defaultTools; "all" enables every known tool.
	Tools []string
}

type Server struct {
	repoRoot string
	enabled  map[string]bool
}

func Serve(repoRoot string, in io.Reader, out io.Writer) error {
	return ServeWithOptions(repoRoot, in, out, Options{})
}

func ServeWithOptions(repoRoot string, in io.Reader, out io.Writer, opts Options) error {
	enabled, err := resolveTools(opts.Tools)
	if err != nil {
		return err
	}
	s := &Server{repoRoot: repoRoot, enabled: enabled}
	scanner := bufio.NewScanner(in)
	const maxCapacity = 10 * 1024 * 1024 // 10MB
	buf := make([]byte, 64*1024)
	scanner.Buffer(buf, maxCapacity)
	encoder := json.NewEncoder(out)
	for scanner.Scan() {
		var req Request
		if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
			_ = encoder.Encode(Response{JSONRPC: "2.0", Error: &Error{Code: -32700, Message: err.Error()}})
			continue
		}
		resp := s.handle(req)
		if resp == nil {
			continue
		}
		if err := encoder.Encode(resp); err != nil {
			return err
		}
	}
	return scanner.Err()
}

func (s *Server) handle(req Request) *Response {
	if req.ID == nil || strings.HasPrefix(req.Method, "notifications/") {
		return nil
	}
	switch req.Method {
	case "initialize":
		return ok(req.ID, map[string]any{
			"protocolVersion": "2024-11-05",
			"capabilities": map[string]any{
				"tools": map[string]any{},
			},
			"serverInfo": map[string]any{
				"name":    "knowblazer",
				"version": "0.1.0",
			},
		})
	case "notifications/initialized":
		return nil
	case "ping":
		return ok(req.ID, map[string]any{})
	case "tools/list":
		return ok(req.ID, map[string]any{"tools": s.toolDefinitions()})
	case "tools/call":
		return s.callTool(req)
	default:
		if strings.HasPrefix(req.Method, "knowblazer_") {
			return s.directToolResult(req.ID, req.Method, req.Params)
		}
		return failWithCode(req.ID, -32601, fmt.Sprintf("unknown method: %s", req.Method))
	}
}

func ok(id any, result any) *Response {
	return &Response{JSONRPC: "2.0", ID: id, Result: result}
}

func fail(id any, message string) *Response {
	return failWithCode(id, -32603, message)
}

func failWithCode(id any, code int64, message string) *Response {
	return &Response{JSONRPC: "2.0", ID: id, Error: &Error{Code: code, Message: message}}
}

func (s *Server) callTool(req Request) *Response {
	name := stringParam(req.Params, "name")
	args := mapParam(req.Params, "arguments")
	if name == "" {
		return fail(req.ID, "tool name is required")
	}
	result := s.directToolResult(req.ID, name, args)
	if result == nil || result.Error != nil {
		return result
	}
	text, ok := result.Result.(string)
	if !ok {
		data, err := json.MarshalIndent(result.Result, "", "  ")
		if err != nil {
			return fail(req.ID, err.Error())
		}
		text = string(data)
	}
	return okResponse(req.ID, text)
}

func okResponse(id any, text string) *Response {
	return ok(id, map[string]any{
		"content": []map[string]string{
			{"type": "text", "text": text},
		},
	})
}

func (s *Server) directToolResult(id any, name string, params map[string]any) *Response {
	if !isKnownTool(name) {
		return failWithCode(id, -32601, fmt.Sprintf("unknown tool: %s", name))
	}
	if !s.enabled[name] {
		return failWithCode(id, -32601, fmt.Sprintf("tool not enabled: %s (enable with --tools)", name))
	}
	// Consolidation and recall packs are handled inside remember/context and
	// by the CLI, so they are not declared as MCP tools.
	switch name {
	case "knowblazer_context":
		task := stringParam(params, "task")
		resolution := projectmap.ResolveProject(s.repoRoot, projectmap.ResolveOptions{
			Workspace: stringParam(params, "workspace"),
			Project:   stringParam(params, "project"),
		})
		evidence := strings.TrimSpace(stringParam(params, "evidence"))
		if _, provided := params["evidence"]; provided && evidence == "" {
			return fail(id, "evidence requires a reference ID")
		}
		for _, name := range []string{"pointer", "selective", "brief"} {
			if value, present := params[name]; present {
				if _, ok := value.(bool); !ok {
					return fail(id, name+" must be boolean")
				}
			}
		}
		pack, err := recall.GenerateTrialAware(s.repoRoot, recall.Options{
			Task: task, Project: resolution.Project,
			Explain: boolParam(params, "explain"), History: boolParam(params, "history"),
			Brief: boolParam(params, "brief"), Evidence: evidence,
			Selective: boolParam(params, "selective"),
			Pointer:   boolParam(params, "pointer"),
		}, os.Stderr)
		if err != nil {
			return fail(id, err.Error())
		}
		return ok(id, string(pack))
	case "knowblazer_remember":
		text := strings.TrimSpace(stringParam(params, "text"))
		if text == "" {
			return fail(id, "text is required")
		}
		if value, present := params["daily"]; present {
			if _, ok := value.(bool); !ok {
				return fail(id, "daily must be boolean")
			}
		}
		var record capture.Record
		for _, field := range []struct {
			name string
			dest *string
		}{
			{"kind", &record.Kind},
			{"when", &record.When},
			{"verify", &record.Verify},
			{"reference", &record.Reference},
		} {
			if _, present := params[field.name]; !present {
				continue
			}
			v := stringParam(params, field.name)
			if strings.TrimSpace(v) == "" || boolParam(params, "daily") {
				return fail(id, field.name+" requires a non-empty string and cannot be used with daily notes")
			}
			*field.dest = v
		}
		if boolParam(params, "daily") {
			project := resolveProject(s.repoRoot, stringParam(params, "workspace"), stringParam(params, "project"))
			path, err := daily.Add(s.repoRoot, daily.AddOptions{Text: text})
			if err != nil {
				return fail(id, err.Error())
			}
			return ok(id, map[string]any{"path": path, "status": "daily", "project": project})
		}
		project, err := projectmap.CaptureProject(s.repoRoot, stringParam(params, "workspace"), stringParam(params, "project"))
		if err != nil {
			return fail(id, err.Error())
		}
		markdown, err := record.Markdown(text)
		if err != nil {
			return fail(id, err.Error())
		}
		result, err := rememberMarkdown(s.repoRoot, markdown, project)
		if err != nil {
			return fail(id, err.Error())
		}
		result["project"] = project
		return ok(id, result)
	case "knowblazer_status":
		state, err := status(s.repoRoot, stringParam(params, "workspace"), stringParam(params, "project"))
		if err != nil {
			return fail(id, err.Error())
		}
		return ok(id, state)
	case "knowblazer_search":
		query := stringParam(params, "query")
		hits, err := index.Search(s.repoRoot, query)
		if err != nil {
			return fail(id, err.Error())
		}
		return ok(id, hits)
	case "knowblazer_capture":
		source := stringParam(params, "file")
		project, err := projectmap.CaptureProject(s.repoRoot, stringParam(params, "workspace"), stringParam(params, "project"))
		if err != nil {
			return fail(id, err.Error())
		}
		result, err := capture.WithOptions(s.repoRoot, source, capture.Options{Project: project})
		if err != nil {
			return fail(id, err.Error())
		}
		return ok(id, result)
	default:
		return failWithCode(id, -32601, fmt.Sprintf("unknown tool: %s", name))
	}
}

// ParseTools validates a --tools/KNOWBLAZER_MCP_TOOLS value. An empty value
// means the default minimal surface.
func ParseTools(value string) ([]string, error) {
	names := splitToolList(value)
	if len(names) == 0 {
		return nil, nil
	}
	if _, err := resolveTools(names); err != nil {
		return nil, err
	}
	return names, nil
}

func isKnownTool(name string) bool {
	for _, known := range toolOrder {
		if known == name {
			return true
		}
	}
	return false
}

func splitToolList(value string) []string {
	var out []string
	for _, raw := range strings.Split(value, ",") {
		if name := strings.TrimSpace(raw); name != "" {
			out = append(out, name)
		}
	}
	return out
}

func resolveTools(tools []string) (map[string]bool, error) {
	known := knownToolDefinitions()
	if len(tools) == 0 {
		tools = defaultTools
	}
	enabled := make(map[string]bool)
	for _, raw := range tools {
		for _, name := range splitToolList(raw) {
			if name == "all" {
				for _, known := range toolOrder {
					enabled[known] = true
				}
				continue
			}
			if _, ok := known[name]; !ok {
				return nil, fmt.Errorf("unknown tool: %s (known: %s, or all)", name, strings.Join(toolOrder, ", "))
			}
			enabled[name] = true
		}
	}
	if len(enabled) == 0 {
		for _, name := range defaultTools {
			enabled[name] = true
		}
	}
	return enabled, nil
}

func (s *Server) toolDefinitions() []map[string]any {
	known := knownToolDefinitions()
	defs := make([]map[string]any, 0, len(toolOrder))
	for _, name := range toolOrder {
		if s.enabled[name] {
			defs = append(defs, known[name])
		}
	}
	return defs
}

// knownToolDefinitions holds every tool knowblazer can declare. Only tools in
// the resolved allowlist reach tools/list; the rest stay CLI-only, which keeps
// their schema cost out of the model context.
func knownToolDefinitions() map[string]map[string]any {
	return map[string]map[string]any{
		"knowblazer_context": toolDefinition("knowblazer_context", "Pull task context (governance plus relevant memory) for a coding task. Call before non-trivial work.", map[string]any{
			"pointer":   map[string]any{"type": "boolean", "description": "Return required context and at most one scoped ID for later evidence expansion."},
			"selective": map[string]any{"type": "boolean", "description": "Include required context and at most one complete matching section. Empty if neither applies."},
			"brief":     map[string]any{"type": "boolean", "description": "Show one short preview and ranked reference IDs."},
			"evidence":  stringSchema("Expand an ID from pointer or brief mode with the same task, history and project."),
			"history":   map[string]any{"type": "boolean", "description": "Include superseded and withdrawn records for historical investigation."},
			"task":      stringSchema("Task description to build context for."),
			"project":   stringSchema("Optional project memory name."),
			"workspace": workspaceSchema(),
		}, []string{"task"}),
		"knowblazer_remember": toolDefinition("knowblazer_remember", "Save a durable, reusable lesson or daily note. Eligible plain notes auto-consolidate. Typed records stay separate.", map[string]any{
			"text":      stringSchema("Lesson text to remember."),
			"kind":      map[string]any{"type": "string", "enum": []string{"lesson", "decision", "failure", "verification"}, "description": "Optional structured record. Requires when."},
			"when":      stringSchema("When this record applies."),
			"verify":    stringSchema("Verification instructions, required for verification records."),
			"reference": stringSchema("Optional source label. Never fetched."),
			"project":   stringSchema("Optional project memory name."),
			"workspace": workspaceSchema(),
			"daily":     map[string]any{"type": "boolean", "description": "Save as a daily note instead of a fresh automatic memory."},
		}, []string{"text"}),
		"knowblazer_status": toolDefinition("knowblazer_status", "Report memory connection, project mapping, and memory counts.", map[string]any{
			"workspace": workspaceSchema(),
			"project":   stringSchema("Optional project memory name override."),
		}, nil),
		"knowblazer_search": toolDefinition("knowblazer_search", "Search the local memory index.", map[string]any{
			"query": stringSchema("Search query."),
		}, []string{"query"}),
		"knowblazer_capture": toolDefinition("knowblazer_capture", "Capture a Markdown file into memory.", map[string]any{
			"file":      stringSchema("Markdown file path to capture."),
			"project":   stringSchema("Optional project name."),
			"workspace": workspaceSchema(),
		}, []string{"file"}),
	}
}

func workspaceSchema() map[string]any {
	return stringSchema("Workspace path used to resolve the project mapping.")
}

func toolDefinition(name string, description string, properties map[string]any, required []string) map[string]any {
	schema := map[string]any{
		"type":       "object",
		"properties": properties,
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	return map[string]any{
		"name":        name,
		"description": description,
		"inputSchema": schema,
	}
}

func stringSchema(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func rememberMarkdown(repoRoot, markdown, project string) (map[string]any, error) {
	result, err := capture.CaptureText(repoRoot, markdown, "mcp:remember", project)
	if err != nil {
		return nil, err
	}
	if result.ScanLevel == scan.High {
		return nil, fmt.Errorf("sensitive content detected; saved to quarantine: %s", result.Path)
	}
	consolidated, err := consolidate.Run(repoRoot)
	if err != nil {
		return nil, err
	}
	resultMap := map[string]any{"path": result.Path, "status": "fresh", "scan_level": result.ScanLevel.String()}
	if len(result.Issues) > 0 {
		resultMap["issues"] = result.Issues
	}
	if consolidated.Count > 0 {
		resultMap["consolidation"] = map[string]any{"status": "synthesized", "path": consolidated.Path, "count": consolidated.Count}
	}
	return resultMap, nil
}

func status(repoRoot string, workspace string, projectOverride string) (map[string]any, error) {
	resolution := projectmap.ResolveProject(repoRoot, projectmap.ResolveOptions{
		Workspace: workspace,
		Project:   projectOverride,
	})
	if resolution.Workspace != "" {
		workspace = resolution.Workspace
	}
	if workspace == "" {
		workspace, _ = os.Getwd()
	}
	project := resolution.Project
	candidates, err := review.List(repoRoot)
	if err != nil {
		return nil, err
	}
	freshCount, err := consolidate.CountFresh(repoRoot)
	if err != nil {
		return nil, err
	}
	synthesizedCount, err := consolidate.CountSynthesized(repoRoot)
	if err != nil {
		return nil, err
	}
	configured := false
	if workspace != "" {
		for _, name := range []string{"CLAUDE.md", "AGENTS.md", "GEMINI.md"} {
			if content, err := os.ReadFile(filepath.Join(workspace, name)); err == nil {
				if strings.Contains(string(content), "KNOWBLAZER-") {
					configured = true
					break
				}
			}
		}
	}
	if !configured {
		home, _ := os.UserHomeDir()
		if home != "" {
			for _, path := range []string{filepath.Join(home, ".agents", "AGENTS.md"), filepath.Join(home, ".claude", "CLAUDE.md")} {
				if content, err := os.ReadFile(path); err == nil && strings.Contains(string(content), "KNOWBLAZER-") {
					configured = true
					break
				}
			}
		}
	}
	diagnostics := make([]string, 0, len(resolution.Diagnostics))
	for _, diagnostic := range resolution.Diagnostics {
		diagnostics = append(diagnostics, diagnostic.Message)
	}
	return map[string]any{
		"repo":                 repoRoot,
		"project":              project,
		"project_source":       resolution.Source,
		"project_diagnostics":  diagnostics,
		"workspace":            workspace,
		"project_memory":       resolution.ProjectMemory,
		"configured":           configured,
		"claude_configured":    configured,
		"fresh_auto_memories":  freshCount,
		"synthesized_memories": synthesizedCount,
		"inbox_candidates":     len(candidates),
	}, nil
}

func resolveProject(repoRoot string, workspace string, project string) string {
	return projectmap.ResolveProject(repoRoot, projectmap.ResolveOptions{
		Workspace: workspace,
		Project:   project,
	}).Project
}

func boolParam(params map[string]any, name string) bool {
	if params == nil {
		return false
	}
	value, _ := params[name].(bool)
	return value
}

func stringParam(params map[string]any, name string) string {
	if params == nil {
		return ""
	}
	value, _ := params[name].(string)
	return value
}

func mapParam(params map[string]any, name string) map[string]any {
	if params == nil {
		return nil
	}
	value, _ := params[name].(map[string]any)
	return value
}
