package cli

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type unexpectedRequest struct{ t *testing.T }

func (u unexpectedRequest) RoundTrip(*http.Request) (*http.Response, error) {
	u.t.Fatal("help attempted a network request")
	return nil, nil
}

func TestHelpBeforeSideEffects(t *testing.T) {
	old := http.DefaultTransport
	http.DefaultTransport = unexpectedRequest{t}
	t.Cleanup(func() { http.DefaultTransport = old })
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", root)
	for _, args := range [][]string{
		{"setup", "--help"}, {"setup", "-h"}, {"setup", "codex", "--global", "--help"}, {"setup", "--skip-mcp", "-h"},
		{"update", "--help"}, {"upgrade", "-h"}, {"upgrade", "--force", "--help"},
	} {
		want, option := "knowblazer update", "--force"
		if args[0] == "setup" {
			want, option = "knowblazer setup", "--repo"
			args = append(args, "--repo", filepath.Join(root, "db"), "--path", filepath.Join(root, "work"))
		}
		var out, e bytes.Buffer
		if code := Run(args, &out, &e); code != 0 || e.Len() != 0 || !strings.Contains(out.String(), want) || !strings.Contains(out.String(), option) {
			t.Fatalf("%v: exit %d stdout %q stderr %q", args, code, out.String(), e.String())
		}
		if items, err := os.ReadDir(root); err != nil || len(items) != 0 {
			t.Fatal(args, items, err)
		}
	}
}

// A bare "help" can be a project name, including during a real setup.
func TestSetupAllowsProjectNamedHelp(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home)
	root := filepath.Join(home, "repo")
	var out, errs bytes.Buffer
	args := []string{"setup", "codex", "--skip-mcp", "--repo", root, "--path", home, "--project", "help"}
	if code := Run(args, &out, &errs); code != 0 {
		t.Fatalf("setup exit %d: %s", code, errs.String())
	}
	if _, err := os.Stat(filepath.Join(root, "projects", "help.md")); err != nil {
		t.Fatal(err)
	}
}
