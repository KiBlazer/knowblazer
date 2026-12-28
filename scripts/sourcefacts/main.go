// Command sourcefacts extracts path evidence from an explicit committed snapshot.
// It does not execute project code, open working files or write to memory.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
)

var modules = []string{"capture", "consolidate", "mcp", "cli", "recall", "index", "setup"}
var revision = regexp.MustCompile("^[0-9a-f]{40}$")
var component = regexp.MustCompile("^[a-zA-Z0-9_.-]{1,64}$")
var words = regexp.MustCompile("[a-z0-9_]+")

type Fact struct {
	File   string
	Line   int
	SHA256 string
	Base   string
	Path   string
}
type packet struct {
	Commit string
	Facts  []Fact
	Scope  string `json:",omitempty"`
	Chain  []Edge `json:",omitempty"`
}

// Require a full path mention or two distinct literal anchors. Only retain
// paths rooted at a known parameter; never render raw neighboring lines.
func relevant(query, path string) bool {
	q := strings.ToLower(query)
	name := strings.ToLower(path)
	for _, field := range strings.FieldsFunc(q, func(r rune) bool { return !strings.ContainsRune("abcdefghijklmnopqrstuvwxyz0123456789_./-", r) }) {
		if strings.ContainsAny(name, "/.") && strings.TrimRight(field, ".") == name {
			return true
		}
	}
	terms := map[string]bool{}
	for _, t := range words.FindAllString(q, -1) {
		terms[t] = true
	}
	hits := map[string]bool{}
	for _, s := range strings.Split(name, "/") {
		if len(s) >= 4 && terms[s] {
			hits[s] = true
		}
	}
	return len(hits) >= 2
}

func extract(file string, src []byte, query string) ([]Fact, error) {
	fs := token.NewFileSet()
	tree, err := parser.ParseFile(fs, file, src, 0)
	if err != nil {
		return nil, err
	}
	valid := map[string]bool{}
	for _, imp := range tree.Imports {
		if imp.Path.Value == `"path/filepath"` && imp.Name == nil {
			valid["filepath"] = true
		}
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(src))
	var out []Fact
	ast.Inspect(tree, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) < 2 || call.Ellipsis.IsValid() {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != "Join" {
			return true
		}
		pkg, ok := sel.X.(*ast.Ident)
		if !ok || !valid[pkg.Name] || pkg.Obj != nil {
			return true
		}
		base, ok := call.Args[0].(*ast.Ident)
		if !ok || (base.Name != "repoRoot" && base.Name != "workspace") {
			return true
		}
		var parts []string
		for _, arg := range call.Args[1:] {
			lit, ok := arg.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil || !component.MatchString(s) || s == "." || s == ".." || strings.EqualFold(s, "quarantine") {
				return true
			}
			parts = append(parts, s)
		}
		path := strings.Join(parts, "/")
		if relevant(query, path) {
			out = append(out, Fact{file, fs.PositionFor(call.Pos(), false).Line, digest, base.Name, path})
		}
		return true
	})
	return out, nil
}

func run(repo, sha, query, exclude string) (packet, error) {
	return inspect(repo, sha, query, exclude, "", "", "", "")
}
func inspect(repo, sha, query, exclude, from, via, to, method string) (packet, error) {
	result := packet{Commit: sha, Facts: []Fact{}}
	if method != "" && (from != "mcp.Serve" || !strings.HasPrefix(method, "knowblazer_")) {
		return result, fmt.Errorf("method requires mcp.Serve and a direct knowblazer_ method")
	}
	if (from == "") != (to == "") || via != "" && from == "" {
		return result, fmt.Errorf("require both -from and -to")
	}
	result.Scope = fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join([]string{"v2", query, exclude, from, via, to, method}, "\x00"))))
	g := graph{}
	if !revision.MatchString(sha) || strings.TrimSpace(query) == "" {
		return result, fmt.Errorf("require full lower-case commit SHA and nonempty query")
	}
	read := func(args ...string) ([]byte, error) {
		cmd := exec.Command("git", append([]string{"--no-replace-objects", "-C", repo}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0")
		return cmd.Output()
	}
	typ, err := read("cat-file", "-t", sha)
	if err != nil || string(typ) != "commit\n" {
		return result, fmt.Errorf("unavailable commit")
	}
	if exclude != "" && !slices.Contains(modules, exclude) {
		return result, fmt.Errorf("unknown target package")
	}
	seen := map[string]bool{}
	files := modules
	if from != "" {
		files = append(slices.Clone(modules), "scan", "projectmap", "textutil")
	}
	for _, m := range files {
		if m == exclude {
			continue
		}
		file := "internal/" + m + "/" + m + ".go"
		entry, err := read("ls-tree", sha, "--", file)
		if err != nil {
			return result, err
		}
		if len(entry) == 0 || !strings.HasPrefix(string(entry), "100") {
			continue
		}
		src, err := read("cat-file", "blob", sha+":"+file)
		if err != nil {
			return result, err
		}
		if from != "" {
			if err := g.add(m, file, src, method); err != nil {
				return result, err
			}
			if !slices.Contains(modules, m) {
				continue
			}
		}
		facts, err := extract(file, src, query)
		if err != nil {
			return result, err
		}
		for _, fact := range facts {
			key := fact.Base + "/" + fact.Path
			if !seen[key] {
				result.Facts = append(result.Facts, fact)
				seen[key] = true
			}
		}
	}
	if from != "" {
		result.Chain = g.route(from, via, to)
	}
	sort.Slice(result.Facts, func(i, j int) bool {
		return result.Facts[i].Base+"/"+result.Facts[i].Path < result.Facts[j].Base+"/"+result.Facts[j].Path
	})
	return result, nil
}

func verify(p packet, saved []byte) error {
	canonical, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if !bytes.Equal(bytes.TrimSpace(saved), canonical) {
		return fmt.Errorf("saved evidence differs from the requested snapshot or selection")
	}
	return nil
}

func main() {
	repo := flag.String("repo", ".", "local Knowblazer repository root")
	sha := flag.String("commit", "", "full commit SHA")
	query := flag.String("query", "", "task text")
	exclude := flag.String("exclude", "", "skip target package")
	saved := flag.String("verify", "", "verify an unchanged JSON packet before reuse")
	from := flag.String("from", "", "entry package.function")
	via := flag.String("via", "", "optional required intermediate function")
	to := flag.String("to", "", "target package.function")
	method := flag.String("method", "", "direct knowblazer_ method branch for mcp.Serve")
	flag.Parse()
	p, err := inspect(*repo, *sha, *query, *exclude, *from, *via, *to, *method)
	if err == nil && *saved != "" {
		var data []byte
		data, err = os.ReadFile(*saved)
		if err == nil {
			err = verify(p, data)
		}
	}
	if err == nil {
		err = json.NewEncoder(os.Stdout).Encode(p)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
