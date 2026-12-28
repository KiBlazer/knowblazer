package eval

import (
	"runtime/debug"
	"strings"
)

const (
	ReportSchema      = "1"
	ScoringVersion    = "1"
	EvaluatorVersion  = "P0-01-v1"
	AlgorithmBaseline = "9024662+scope-v1"
)

// evaluatorCommit can be stamped at build time after the evaluator is frozen:
// go build -ldflags "-X github.com/knowblazer/knowblazer/internal/eval.evaluatorCommit=$(git rev-parse HEAD)" ./cmd/knowblazer
var evaluatorCommit string

func shortCommit(commit string) string {
	if len(commit) > 12 {
		return commit[:12]
	}
	return commit
}

func evaluatorLabel(stamped, revision string, modified, haveVCS bool) string {
	if stamped = strings.TrimSpace(stamped); stamped != "" {
		return EvaluatorVersion + "@" + shortCommit(stamped)
	}
	if haveVCS && revision != "" {
		if modified {
			return EvaluatorVersion + "+uncommitted"
		}
		return EvaluatorVersion + "@" + shortCommit(revision)
	}
	return EvaluatorVersion + "+uncommitted"
}

func buildRevision() (string, bool, bool) {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "", false, false
	}
	revision := ""
	modified := false
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value
		case "vcs.modified":
			modified = setting.Value == "true"
		}
	}
	return revision, modified, revision != ""
}

func evaluatorIdentity() string {
	revision, modified, haveVCS := buildRevision()
	return evaluatorLabel(evaluatorCommit, revision, modified, haveVCS)
}
