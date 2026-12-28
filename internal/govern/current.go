package govern

import "strings"

// Metadata parses the same flat Markdown fields used by the review command.
func Metadata(content string) map[string][]string {
	fields, _, _ := parseFrontMatter(strings.ReplaceAll(content, "\r\n", "\n"))
	return fields
}

// ClusterProject keeps curated records intact instead of losing their identity,
// evidence or replacement edges in an automatically generated summary.
func ClusterProject(content string) (string, bool) {
	fields := Metadata(content)
	for _, key := range []string{"memory_kind", "id", "memory_id", "experience_id", "scope", "scopes", "topic", "topics", "tags", "supersedes", "supersede", "verified", "verification", "validity", "expires_at"} {
		if _, ok := fields[key]; ok {
			return "", false
		}
	}
	if len(fields["project"]) > 1 {
		return "", false
	}
	return firstValue(fields, "project"), true
}

type Decision struct {
	Hidden  bool
	Warning string
}

// Current uses the already-read recall files. It never runs the quadratic
// duplicate inspection or resolves links to unavailable documents.
func Current(files map[string]string, project string, history bool) map[string]Decision {
	out := make(map[string]Decision)
	var docs []*document
	for path, text := range files {
		f := Metadata(text)
		if len(f) == 0 {
			docs = append(docs, &document{path: path})
			continue
		}
		projects := append([]string{}, f["project"]...)
		for _, s := range collectValues(f, "scope", "scopes") {
			if strings.HasPrefix(strings.ToLower(s), "project:") {
				projects = append(projects, strings.TrimSpace(s[len("project:"):]))
			}
		}
		if len(projects) > 0 && !containsProject(projects, project) {
			out[path] = Decision{Hidden: true}
			continue
		}
		status := strings.ToLower(firstValue(f, "status"))
		validity := strings.ToLower(firstValue(f, "validity"))
		if inactive(status) || inactive(validity) || status == "superseded" || validity == "superseded" {
			out[path] = Decision{Hidden: !history, Warning: "Historical record, no longer current."}
			continue
		}
		doc := &document{path: path, id: firstValue(f, "id", "experience_id", "memory_id"), status: status,
			topics: collectValues(f, "topic", "topics", "tags"), scopes: collectValues(f, "scope", "scopes", "project"),
			supersedes: collectValues(f, "supersedes", "supersede")}
		// Only explicit metadata may suppress a file. Quoted examples in prose
		// must never turn into deletion instructions.
		docs = append(docs, doc)
	}
	report, _ := resolveSupersedes(docs)
	for _, edge := range report.Edges {
		out[edge.To] = Decision{Hidden: !history, Warning: "Historical record, explicitly superseded."}
	}
	for _, conflict := range report.Conflicts {
		for _, p := range conflict.Paths {
			if !out[p].Hidden {
				out[p] = Decision{Warning: "Conflicting lineage. Verify against current project evidence before use."}
			}
		}
	}
	return out
}

func containsProject(values []string, project string) bool {
	for _, p := range values {
		if project != "" && strings.TrimSpace(p) == project {
			return true
		}
	}
	return false
}

// Historical excludes ordinary raw inputs that were already consolidated.
func Historical(content string) bool {
	f := Metadata(content)
	s := strings.ToLower(firstValue(f, "status"))
	return inactive(s) || s == "superseded"
}

// Fresh checks the metadata rather than quoted examples in the body.
func Fresh(content string) bool {
	// Legacy automatic notes used a single leading status line.
	if strings.HasPrefix(content, "status:") {
		line, _, _ := strings.Cut(content, "\n")
		switch parseScalar(strings.TrimPrefix(line, "status:")) {
		case "fresh", "auto_promoted":
			return true
		}
	}
	switch strings.ToLower(firstValue(Metadata(content), "status")) {
	case "fresh", "auto_promoted":
		return true
	}
	return false
}
