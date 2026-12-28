package recall

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCurrentScopeAndHistory(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "experience")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for id, meta := range map[string]string{"firstmark": "project: atlas", "lastmark": "project: atlas\nsupersedes: firstmark", "foreignmark": "project: other", "invalidmark": "status: revoked", "legacy": ""} {
		text := "---\nid: " + id + "\n" + meta + "\n---\n# orchiddeploy\norchiddeploy " + id
		if err := os.WriteFile(filepath.Join(dir, id+".md"), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ project, task, yes, no string }{
		{"atlas", "orchiddeploy", "lastmark legacy", "firstmark foreignmark invalidmark"},
		{"atlas", "history orchiddeploy", "firstmark lastmark invalidmark", "foreignmark"},
		{"", "orchiddeploy", "legacy", "firstmark lastmark invalidmark foreignmark"},
	} {
		pack, err := Generate(root, Options{Task: c.task, History: strings.HasPrefix(c.task, "history"), Project: c.project, MinScore: 0.001})
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range strings.Fields(c.yes) {
			if !strings.Contains(string(pack), "orchiddeploy "+s) {
				t.Errorf("missing %s", s)
			}
		}
		for _, s := range strings.Fields(c.no) {
			if strings.Contains(string(pack), "orchiddeploy "+s) {
				t.Errorf("unexpected %s in %s", s, pack)
			}
		}
	}
}
