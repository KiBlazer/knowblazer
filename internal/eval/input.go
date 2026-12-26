package eval

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/knowblazer/knowblazer/internal/recall"
)

var invalid = errors.New("unsafe path or invalid input")

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func check(path string) error {
	if path == "" || strings.Contains(path, "\\") {
		return invalid
	}
	for _, s := range strings.Split(path, "/") {
		if s == ".." || strings.EqualFold(s, "quarantine") {
			return invalid
		}
	}
	abs, e := filepath.Abs(path)
	if e != nil {
		return e
	}
	curr := filepath.VolumeName(abs) + string(filepath.Separator)
	for _, s := range strings.Split(strings.TrimPrefix(abs, curr), string(filepath.Separator)) {
		if strings.EqualFold(s, "quarantine") {
			return invalid
		}
		curr = filepath.Join(curr, s)
		st, e := os.Lstat(curr)
		if e != nil {
			return e
		}
		if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() && !st.Mode().IsRegular() {
			return invalid
		}
	}
	return nil
}

func read(path string) ([]byte, error) {
	if e := check(path); e != nil {
		return nil, e
	}
	return os.ReadFile(path)
}

type Source struct{ ID, Ref, SHA256 string }
type snapshot struct {
	Files       map[string]string
	Bodies, IDs map[string]string
	Manifest    []Source
	Hash        string
}

func freeze(root string, now time.Time, cases []Case) (snapshot, error) {
	s := snapshot{Files: map[string]string{}, Bodies: map[string]string{}, IDs: map[string]string{}}
	if e := check(root); e != nil {
		return s, e
	}
	paths := map[string]bool{"profile/preferences.md": true, "profile/decision-principles.md": true}
	for _, t := range []time.Time{now, now.AddDate(0, 0, -1)} {
		paths["daily/"+t.Format("2006-01-02")+".md"] = true
	}
	for _, c := range cases {
		if c.Project != "" {
			paths["projects/"+c.Project+".md"] = true
		}
	}
	exp := filepath.Join(root, "experience")
	e := filepath.WalkDir(exp, func(p string, d os.DirEntry, e error) error {
		if e != nil {
			if p == exp && os.IsNotExist(e) {
				return nil
			}
			return e
		}
		if strings.EqualFold(d.Name(), "quarantine") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return invalid
		}
		if !d.IsDir() && filepath.Ext(p) == ".md" && !strings.EqualFold(d.Name(), "README.md") {
			rel, e := filepath.Rel(root, p)
			if e != nil {
				return e
			}
			paths[filepath.ToSlash(rel)] = true
		}
		return nil
	})
	if e != nil {
		return s, e
	}
	var names []string
	for p := range paths {
		names = append(names, p)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, p := range names {
		b, e := read(filepath.Join(root, p))
		if os.IsNotExist(e) && !strings.HasPrefix(p, "experience/") {
			continue
		}
		if e != nil {
			return s, e
		}
		if !utf8.Valid(b) {
			return s, invalid
		}
		s.Files[p] = digest(b)
		fmt.Fprintf(h, "%s\x00%s\n", p, s.Files[p])
		if strings.HasPrefix(p, "experience/") {
			for ref, body := range recall.Sections(root, p, string(b)) {
				s.Bodies[ref] = body
			}
		}
	}
	s.Hash = fmt.Sprintf("%x", h.Sum(nil))
	var refs []string
	for ref := range s.Bodies {
		refs = append(refs, ref)
	}
	sort.Strings(refs)
	for i, ref := range refs {
		id := fmt.Sprintf("S%06d", i+1)
		s.IDs[ref] = id
		s.Manifest = append(s.Manifest, Source{id, ref, digest([]byte(s.Bodies[ref]))})
	}
	return s, nil
}
