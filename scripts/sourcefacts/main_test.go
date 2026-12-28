package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const sample = `package sample
import "path/filepath"
func f(repoRoot,workspace string, dynamic string){
 // filepath.Join(repoRoot,"experience","fake")
 _=filepath.Join(repoRoot,"experience","auto")
 _=filepath.Join(repoRoot,"experience",dynamic)
 _=filepath.Join(workspace,"AGENTS.md")
 _=filepath.Join(repoRoot,"experience","..")
 _=filepath.Join(repoRoot,"experience")
 _=filepath.Join(repoRoot,"quarantine","auto")
}
`

func TestSelect(t *testing.T) {
	for _, tc := range []struct {
		q, path string
		line    int
	}{
		{"auto experience notes", "experience/auto", 5}, {"experience/auto", "experience/auto", 5}, {"read AGENTS.md.", "AGENTS.md", 7}, {"experience", "", 0}, {"auto", "", 0}, {"AGENTS.md.bak", "", 0}, {"quarantine/auto", "", 0}, {"experience/fake", "", 0}, {"experience/..", "", 0}, {"JSON payload", "", 0}} {
		rows, e := extract("sample.go", []byte(sample), tc.q)
		if e != nil {
			t.Fatal(e)
		}
		if tc.line == 0 {
			if len(rows) > 0 {
				t.Fatal(tc, rows)
			}
			continue
		}
		if len(rows) != 1 || rows[0].Line != tc.line || rows[0].Path != tc.path || len(rows[0].SHA256) != 64 {
			t.Fatal(tc, rows)
		}
	}
}
func TestSnapshot(t *testing.T) {
	d := t.TempDir()
	git := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = d
		cmd.Env = []string{"HOME=" + d, "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1"}
		out, e := cmd.CombinedOutput()
		if e != nil {
			t.Fatal(e, string(out))
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q")
	dir := filepath.Join(d, "internal", "capture")
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	path := filepath.Join(dir, "capture.go")
	if e := os.WriteFile(path, []byte(sample), 0600); e != nil {
		t.Fatal(e)
	}
	git("add", ".")
	git("-c", "user.name=Fixture", "-c", "user.email=test@example.invalid", "commit", "-qm", "fixture")
	sha := git("rev-parse", "HEAD")
	if e := os.WriteFile(path, []byte("broken"), 0600); e != nil {
		t.Fatal(e)
	}
	r, e := run(d, sha, "experience auto", "")
	if e != nil || len(r.Facts) != 1 || r.Commit != sha {
		t.Fatal(r, e)
	}
	r, e = run(d, sha, "experience auto", "capture")
	if e != nil || len(r.Facts) != 0 {
		t.Fatal(r, e)
	}
	for _, ref := range []string{"HEAD", sha[:12], strings.Repeat("0", 40)} {
		if _, e = run(d, ref, "experience auto", ""); e == nil {
			t.Fatal(ref)
		}
	}
}

func TestVerify(t *testing.T) {
	p := packet{Commit: "abc", Facts: []Fact{}}
	if err := verify(p, []byte(`{"Commit":"abc","Facts":[]}`+"\n")); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`{"Commit":"old","Facts":[]}`, `{"Commit":"abc","Facts":null}`, `{}`, `{"Commit":"abc","Facts":[],"Facts":[]}`} {
		if verify(p, []byte(bad)) == nil {
			t.Fatal(bad)
		}
	}
}
