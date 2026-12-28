package projectmap

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type Mapping struct {
	Path    string `json:"path"`
	Project string `json:"project"`
}

type Store struct {
	Mappings []Mapping `json:"mappings"`
}

// Diagnostic describes a non-fatal project resolution problem. Stale and
// ambiguous mappings are reported instead of silently selecting arbitrary
// context.
type Diagnostic struct {
	Code    string
	Message string
}

// Resolution is the shared project-resolution result used by the CLI and MCP.
type Resolution struct {
	Workspace     string
	Project       string
	Source        string
	MappingPath   string
	GitRoot       string
	MainWorktree  string
	ProjectMemory string
	Diagnostics   []Diagnostic
}

// ResolveOptions configures project resolution. Project is an explicit
// override; Workspace defaults to the current working directory.
type ResolveOptions struct {
	Workspace string
	Project   string
}

type AuditIssue struct {
	Code     string
	Severity string // "warn" or "fail"
	Message  string
}

func Set(repoRoot string, workspacePath string, project string) error {
	if _, err := ProjectFile(repoRoot, project); err != nil {
		return err
	}
	abs, err := filepath.Abs(workspacePath)
	if err != nil {
		return err
	}
	abs = filepath.Clean(abs)
	store, err := load(repoRoot)
	if err != nil {
		return err
	}
	for i, mapping := range store.Mappings {
		if mapping.Path == abs {
			store.Mappings[i].Project = project
			return save(repoRoot, store)
		}
	}
	store.Mappings = append(store.Mappings, Mapping{Path: abs, Project: project})
	sort.Slice(store.Mappings, func(i, j int) bool { return store.Mappings[i].Path < store.Mappings[j].Path })
	return save(repoRoot, store)
}

func Clear(repoRoot string, workspacePath string) error {
	abs, err := filepath.Abs(workspacePath)
	if err != nil {
		return err
	}
	abs = filepath.Clean(abs)
	store, err := load(repoRoot)
	if err != nil {
		return err
	}
	var out []Mapping
	for _, mapping := range store.Mappings {
		if mapping.Path != abs {
			out = append(out, mapping)
		}
	}
	store.Mappings = out
	return save(repoRoot, store)
}

func List(repoRoot string) ([]Mapping, error) {
	store, err := load(repoRoot)
	if err != nil {
		return nil, err
	}
	return store.Mappings, nil
}

// Resolve returns the longest path-based mapping for a workspace. It preserves
// the original mapping-only contract; ResolveProject adds explicit overrides,
// Git/worktree handling, safe fallback, and diagnostics.
func Resolve(repoRoot string, workspacePath string) (string, bool, error) {
	res := resolveInternal(repoRoot, workspacePath, "", false)
	for _, d := range res.Diagnostics {
		if d.Code == "store" || d.Code == "ambiguous" {
			return "", false, errors.New(d.Message)
		}
	}
	if res.Project == "" || (res.Source != "mapping" && res.Source != "ambiguous") {
		return "", false, nil
	}
	return res.Project, true, nil
}

// ResolveProject resolves a workspace consistently for CLI and MCP callers.
// Explicit project overrides win; otherwise the longest nested mapping wins,
// bounded by the nearest Git repository/worktree boundary. Unmapped workspaces
// use the Git root or directory name. Stale or ambiguous mappings abstain.
func ResolveProject(repoRoot string, opts ResolveOptions) Resolution {
	res := resolveInternal(repoRoot, opts.Workspace, opts.Project, true)
	if info, err := os.Stat(res.Workspace); res.Source != "explicit" && res.Workspace != "" && (err != nil || !info.IsDir()) {
		res.Diagnostics = append(res.Diagnostics, Diagnostic{Code: "stale", Message: "workspace is missing or is not a directory: " + res.Workspace})
	}
	for _, d := range res.Diagnostics {
		switch d.Code {
		case "store", "stale", "ambiguous":
			res.Project = ""
			res.ProjectMemory = "unmapped"
			return res
		}
	}
	return res
}

func resolveInternal(repoRoot string, workspacePath string, explicitProject string, fallback bool) Resolution {
	var res Resolution
	if strings.TrimSpace(workspacePath) == "" {
		if cwd, err := os.Getwd(); err == nil {
			workspacePath = cwd
		}
	}
	if workspacePath != "" {
		res.Workspace = canonicalPath(workspacePath)
	}
	gitRoot, mainRoot, linked := findGitRoot(res.Workspace)
	res.GitRoot = gitRoot
	if linked {
		res.MainWorktree = mainRoot
	}

	explicit := strings.TrimSpace(explicitProject)
	if explicit != "" {
		res.Project = explicit
		res.Source = "explicit"
		res.ProjectMemory = ProjectMemoryState(repoRoot, explicit)
		return res
	}
	if res.Workspace == "" {
		res.Source = "none"
		res.ProjectMemory = "unmapped"
		return res
	}

	store, err := load(repoRoot)
	if err != nil {
		res.Diagnostics = append(res.Diagnostics, Diagnostic{Code: "store", Message: "could not read project mappings: " + err.Error()})
		if !fallback {
			res.Source = "none"
			res.ProjectMemory = "unmapped"
			return res
		}
		return finishFallback(repoRoot, res, gitRoot, mainRoot, linked)
	}

	match := matchMappings(store.Mappings, res.Workspace, gitRoot)
	res.Diagnostics = append(res.Diagnostics, match.Diagnostics...)
	if match.Ambiguous {
		res.Source = "ambiguous"
		if !fallback {
			res.ProjectMemory = "unmapped"
			return res
		}
		return finishFallback(repoRoot, res, gitRoot, mainRoot, linked)
	}
	if match.Project != "" {
		res.Project = match.Project
		res.Source = "mapping"
		res.MappingPath = match.Path
		res.ProjectMemory = ProjectMemoryState(repoRoot, match.Project)
		appendMissingProjectDiagnostic(&res)
		return res
	}

	// A linked worktree is a distinct Git boundary, but it belongs to the same
	// repository. If no mapping matched the worktree path, try the main worktree
	// mapping before falling back to the repository name.
	if linked && mainRoot != "" {
		mainMatch := matchMappings(store.Mappings, mainRoot, mainRoot)
		if mainMatch.Ambiguous {
			res.Diagnostics = append(res.Diagnostics, mainMatch.Diagnostics...)
			res.Source = "ambiguous"
			if fallback {
				return finishFallback(repoRoot, res, gitRoot, mainRoot, linked)
			}
			res.ProjectMemory = "unmapped"
			return res
		}
		if mainMatch.Project != "" {
			res.Diagnostics = append(res.Diagnostics, mainMatch.Diagnostics...)
			res.Project = mainMatch.Project
			res.Source = "mapping"
			res.MappingPath = mainMatch.Path
			res.ProjectMemory = ProjectMemoryState(repoRoot, mainMatch.Project)
			appendMissingProjectDiagnostic(&res)
			return res
		}
	}

	if !fallback {
		res.Source = "none"
		res.ProjectMemory = "unmapped"
		return res
	}
	return finishFallback(repoRoot, res, gitRoot, mainRoot, linked)
}

func finishFallback(repoRoot string, res Resolution, gitRoot, mainRoot string, linked bool) Resolution {
	project, source := inferFallbackProject(res.Workspace, gitRoot, mainRoot, linked)
	if res.Source != "ambiguous" {
		res.Source = source
	}
	res.Project = project
	res.ProjectMemory = ProjectMemoryState(repoRoot, project)
	return res
}

type mappingMatch struct {
	Project     string
	Path        string
	Ambiguous   bool
	Diagnostics []Diagnostic
}

func matchMappings(mappings []Mapping, workspace string, gitRoot string) mappingMatch {
	groups := map[string]map[string]bool{}
	display := map[string]string{}
	for _, mapping := range mappings {
		project := strings.TrimSpace(mapping.Project)
		if project == "" || strings.TrimSpace(mapping.Path) == "" {
			continue
		}
		path := canonicalPath(mapping.Path)
		if groups[path] == nil {
			groups[path] = map[string]bool{}
			display[path] = mapping.Path
		}
		groups[path][project] = true
	}
	var candidates []string
	for path := range groups {
		if !isWithin(path, workspace) {
			continue
		}
		// A mapping from an outer repository must not leak across a nested Git
		// boundary. Mappings at or below the nearest Git root still apply.
		if gitRoot != "" && path != gitRoot && isWithin(path, gitRoot) {
			continue
		}
		candidates = append(candidates, path)
	}
	if len(candidates) == 0 {
		return mappingMatch{}
	}
	sort.Slice(candidates, func(i, j int) bool {
		if len(candidates[i]) != len(candidates[j]) {
			return len(candidates[i]) > len(candidates[j])
		}
		return candidates[i] < candidates[j]
	})
	best := candidates[0]
	var projects []string
	for project := range groups[best] {
		projects = append(projects, project)
	}
	sort.Strings(projects)
	if len(projects) > 1 {
		return mappingMatch{
			Ambiguous: true,
			Diagnostics: []Diagnostic{{
				Code:    "ambiguous",
				Message: "ambiguous project mappings for " + best + ": " + strings.Join(projects, ", "),
			}},
		}
	}
	result := mappingMatch{Project: projects[0], Path: best}
	if info, err := os.Stat(best); err != nil {
		if os.IsNotExist(err) {
			result.Diagnostics = append(result.Diagnostics, Diagnostic{Code: "stale", Message: "stale mapping: " + display[best] + " does not exist"})
		} else {
			result.Diagnostics = append(result.Diagnostics, Diagnostic{Code: "stale", Message: "stale mapping: " + display[best] + " is not accessible: " + err.Error()})
		}
	} else if !info.IsDir() {
		result.Diagnostics = append(result.Diagnostics, Diagnostic{Code: "stale", Message: "stale mapping: " + display[best] + " is not a directory"})
	}
	return result
}

func appendMissingProjectDiagnostic(res *Resolution) {
	if res.ProjectMemory != "missing" || res.Project == "" {
		return
	}
	res.Diagnostics = append(res.Diagnostics, Diagnostic{
		Code:    "missing",
		Message: "stale mapping: project memory projects/" + res.Project + ".md is missing",
	})
}

// InferProjectName derives a safe fallback project name for a workspace using
// the same Git/worktree boundary rules as ResolveProject, without running Git.
func InferProjectName(workspace string) string {
	canonical := canonicalPath(workspace)
	gitRoot, mainRoot, linked := findGitRoot(canonical)
	name, _ := inferFallbackProject(canonical, gitRoot, mainRoot, linked)
	return name
}

// Audit reports mapping problems for `doctor projects`: stale paths, ambiguous
// duplicates, and missing or still-template project memory files.
func Audit(repoRoot string) ([]AuditIssue, error) {
	store, err := load(repoRoot)
	if err != nil {
		return nil, err
	}
	groups := map[string]map[string]bool{}
	for _, mapping := range store.Mappings {
		project := strings.TrimSpace(mapping.Project)
		if project == "" {
			continue
		}
		path := canonicalPath(mapping.Path)
		if groups[path] == nil {
			groups[path] = map[string]bool{}

		}
		groups[path][project] = true
	}
	var paths []string
	for path := range groups {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	var issues []AuditIssue
	for _, path := range paths {
		var projects []string
		for project := range groups[path] {
			projects = append(projects, project)
		}
		sort.Strings(projects)
		if len(projects) > 1 {
			issues = append(issues, AuditIssue{
				Code:     "ambiguous",
				Severity: "warn",
				Message:  "ambiguous project mappings for " + path + ": " + strings.Join(projects, ", "),
			})
		}
	}

	sorted := append([]Mapping(nil), store.Mappings...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Path != sorted[j].Path {
			return sorted[i].Path < sorted[j].Path
		}
		return sorted[i].Project < sorted[j].Project
	})
	seen := map[string]bool{}
	for _, mapping := range sorted {
		project := strings.TrimSpace(mapping.Project)
		if project == "" {
			issues = append(issues, AuditIssue{Code: "invalid", Severity: "warn", Message: "mapping has an empty project name: " + mapping.Path})
			continue
		}
		key := canonicalPath(mapping.Path) + "\x00" + project
		path := canonicalPath(mapping.Path)
		info, err := os.Stat(path)
		if !seen[key] {
			seen[key] = true
			if err != nil {
				issues = append(issues, AuditIssue{
					Code:     "stale",
					Severity: "warn",
					Message:  "stale mapping: " + mapping.Path + " -> " + project + " (path does not exist)",
				})
			} else if !info.IsDir() {
				issues = append(issues, AuditIssue{
					Code:     "stale",
					Severity: "warn",
					Message:  "stale mapping: " + mapping.Path + " -> " + project + " (path is not a directory)",
				})
			}
			state := ProjectMemoryState(repoRoot, project)
			switch state {
			case "missing":
				issues = append(issues, AuditIssue{
					Code:     "missing-project",
					Severity: "warn",
					Message:  "missing project memory: projects/" + project + ".md (mapping " + mapping.Path + ")",
				})
			case "scaffold":
				issues = append(issues, AuditIssue{
					Code:     "template",
					Severity: "warn",
					Message:  "empty project template: projects/" + project + ".md (mapping " + mapping.Path + ")",
				})
			case "unknown", "invalid":
				issues = append(issues, AuditIssue{
					Code:     "unreadable-project",
					Severity: "warn",
					Message:  "could not read project memory: projects/" + project + ".md (mapping " + mapping.Path + ")",
				})
			}
		}
	}
	return issues, nil
}

// ProjectMemoryState classifies projects/<project>.md for status and audit.
func ProjectMemoryState(repoRoot string, project string) string {
	if strings.TrimSpace(project) == "" {
		return "unmapped"
	}
	path, err := ProjectFile(repoRoot, project)
	if err != nil {
		return "invalid"
	}
	content, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return "missing"
	}
	if err != nil {
		return "unknown"
	}
	if IsTemplateProjectContent(string(content)) {
		return "scaffold"
	}
	return "active"
}

// IsTemplateProjectContent reports whether a project file contains only the
// generated scaffold/empty template, so recall can skip it.
func IsTemplateProjectContent(content string) bool {
	placeholders := []string{
		"Add what this project is for.",
		"Add durable project context here.",
		"Add durable project constraints here.",
		"Add constraints future agents must preserve.",
		"Add build, test, lint, deploy, and smoke-test commands.",
		"Add recurring debugging, deployment, or environment lessons.",
		"Add project-memory gaps worth filling later.",
	}
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "- Path:") {
			continue
		}
		isPlaceholder := false
		for _, placeholder := range placeholders {
			if strings.TrimPrefix(trimmed, "- ") == placeholder {
				isPlaceholder = true
				break
			}
		}
		if !isPlaceholder {
			return false
		}
	}
	return true
}

func canonicalPath(value string) string {
	if value == "" {
		return ""
	}
	abs, err := filepath.Abs(value)
	if err != nil {
		return filepath.Clean(value)
	}
	abs = filepath.Clean(abs)
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(resolved)
	}
	// For paths that do not exist yet, canonicalize the nearest existing
	// ancestor and keep the remaining lexical suffix.
	var suffix []string
	current := abs
	for {
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		suffix = append([]string{filepath.Base(current)}, suffix...)
		current = parent
		if resolved, err := filepath.EvalSymlinks(current); err == nil {
			parts := append([]string{resolved}, suffix...)
			return filepath.Clean(filepath.Join(parts...))
		}
	}
	return abs
}

func isWithin(base string, target string) bool {
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel))
}

func findGitRoot(workspace string) (gitRoot string, mainRoot string, linked bool) {
	if workspace == "" {
		return "", "", false
	}
	start := filepath.Clean(workspace)
	if info, err := os.Stat(start); err == nil && !info.IsDir() {
		start = filepath.Dir(start)
	}
	for dir := start; ; dir = filepath.Dir(dir) {
		gitPath := filepath.Join(dir, ".git")
		info, err := os.Lstat(gitPath)
		if err == nil {
			if !info.Mode().IsRegular() || info.Size() > 4096 {
				return dir, "", false
			}
			content, readErr := os.ReadFile(gitPath)
			if readErr == nil {
				if gitDir, ok := parseGitDir(content, dir); ok {
					if main, isLinked := linkedMainWorktree(gitDir); isLinked {
						if main != "" && dirExists(main) {
							return dir, main, true
						}
						return dir, "", false
					}
				}
			}
			return dir, "", false
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
	}
	return "", "", false
}

func parseGitDir(content []byte, root string) (string, bool) {
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "gitdir:") {
			continue
		}
		value := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
		if value == "" {
			return "", false
		}
		if !filepath.IsAbs(value) {
			value = filepath.Join(root, value)
		}
		return filepath.Clean(value), true
	}
	return "", false
}

func linkedMainWorktree(gitDir string) (string, bool) {
	if filepath.Base(filepath.Dir(gitDir)) != "worktrees" {
		return "", false
	}
	commonDir := filepath.Dir(filepath.Dir(gitDir))
	if content, err := os.ReadFile(filepath.Join(gitDir, "commondir")); err == nil {
		value := strings.TrimSpace(string(content))
		if value != "" {
			if filepath.IsAbs(value) {
				commonDir = filepath.Clean(value)
			} else {
				commonDir = filepath.Clean(filepath.Join(gitDir, value))
			}
		}
	}
	if filepath.Base(commonDir) != ".git" {
		return "", false
	}
	return filepath.Dir(commonDir), true
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func inferFallbackProject(workspace, gitRoot, mainRoot string, linked bool) (string, string) {
	if linked && mainRoot != "" {
		if name := safeBase(mainRoot); name != "" {
			return name, "git-fallback"
		}
	}
	if gitRoot != "" {
		if name := safeBase(gitRoot); name != "" {
			return name, "git-fallback"
		}
	}
	if name := safeBase(workspace); name != "" {
		return name, "directory-fallback"
	}
	return "", "none"
}

func safeBase(path string) string {
	if path == "" {
		return ""
	}
	base := filepath.Base(filepath.Clean(path))
	if base == "" || base == "." || base == ".." || base == string(filepath.Separator) {
		return ""
	}
	return base
}

func load(repoRoot string) (Store, error) {
	path, err := storePath(repoRoot)
	if err != nil {
		return Store{}, err
	}
	content, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		content, err = os.ReadFile(filepath.Join(repoRoot, ".knowblazer", "projects.json"))
		if errors.Is(err, os.ErrNotExist) {
			return Store{}, nil
		}
	}
	if err != nil {
		return Store{}, err
	}
	var store Store
	if err := json.Unmarshal(content, &store); err != nil {
		return Store{}, err
	}
	return store, nil
}

func save(repoRoot string, store Store) error {
	path, err := storePath(repoRoot)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	content, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return err
	}
	content = append(content, '\n')
	return os.WriteFile(path, content, 0o600)
}

// storePath namespaces machine-local mappings by the canonical memory repository path.
func storePath(repoRoot string) (string, error) {
	root, err := filepath.Abs(repoRoot)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(root))
	return filepath.Join(configDir, "knowblazer", "projects", hex.EncodeToString(sum[:])+".json"), nil
}

// ProjectFile restricts a project key to one regular Markdown file. Missing
// paths are allowed so setup can create new project scaffolds.
func ProjectFile(root, key string) (string, error) {
	if strings.TrimSpace(key) == "" || !filepath.IsLocal(key) || key == "." || strings.ContainsAny(key, "/\\:\x00\n\r") {
		return "", errors.New("invalid project name")
	}
	dir := filepath.Join(root, "projects")
	file := filepath.Join(dir, key+".md")
	for _, path := range []string{dir, file} {
		info, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		if (path == dir && !info.IsDir()) || (path == file && !info.Mode().IsRegular()) {
			return "", errors.New("unsafe project memory path")
		}
	}
	return file, nil
}

// CaptureProject persists only explicit names, configured mappings and Git roots.
// A directory name alone is not reliable enough for a durable scope.
func CaptureProject(root, workspace, explicit string) (string, error) {
	r := ResolveProject(root, ResolveOptions{Workspace: workspace, Project: explicit})
	if r.Project == "" || r.Source == "directory-fallback" {
		return "", nil
	}
	if _, err := ProjectFile(root, r.Project); err != nil {
		return "", err
	}
	return r.Project, nil
}
