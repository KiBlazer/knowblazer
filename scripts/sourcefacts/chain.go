package main

import (
	"crypto/sha256"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"strconv"
	"strings"
)

type Edge struct {
	Caller, Callee, File string
	Line                 int
	SHA256               string
}
type graph map[string][]Edge

func (g graph) add(pkg, file string, src []byte, method string) error {
	fs := token.NewFileSet()
	tree, err := parser.ParseFile(fs, file, src, 0)
	if err != nil {
		return err
	}
	if tree.Name.Name != pkg {
		return fmt.Errorf("package mismatch in %s", file)
	}
	imports := map[string]string{}
	const prefix = "github.com/knowblazer/knowblazer/internal/"
	for _, imp := range tree.Imports {
		name, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if strings.HasPrefix(name, prefix) && path.Dir(name) == strings.TrimSuffix(prefix, "/") {
			name = path.Base(name)
		} else if name != "bufio" {
			continue
		}
		alias := name
		if imp.Name != nil {
			alias = imp.Name.Name
		}
		imports[alias] = name
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(src))
	for _, decl := range tree.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		caller := pkg + "." + fn.Name.Name
		var receiver *ast.Object
		if fn.Recv != nil {
			field := fn.Recv.List[0]
			ptr, ok := field.Type.(*ast.StarExpr)
			if !ok {
				continue
			}
			typ, ok := ptr.X.(*ast.Ident)
			if !ok || typ.Name != "Server" || pkg != "mcp" || len(field.Names) != 1 {
				continue
			}
			receiver = field.Names[0].Obj
			caller = "mcp.Server." + fn.Name.Name
		}
		g[caller] = nil
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if _, nested := n.(*ast.FuncLit); nested {
				return false
			}
			if branch, ok := n.(*ast.CaseClause); ok && method != "" && (caller == "mcp.handle" || caller == "mcp.directToolResult" || caller == "mcp.Server.directToolResult" || caller == "mcp.Server.handle") {
				if caller == "mcp.Server.handle" && len(branch.List) == 0 {
					return true
				}
				for _, item := range branch.List {
					if lit, ok := item.(*ast.BasicLit); ok && lit.Kind == token.STRING {
						if value, err := strconv.Unquote(lit.Value); err == nil && value == method {
							return true
						}
					}
				}
				return false
			}
			c, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			var target string
			switch x := c.Fun.(type) {
			case *ast.Ident:
				if x.Obj == nil || x.Obj.Kind != ast.Fun {
					return true
				}
				target = pkg + "." + x.Name
			case *ast.SelectorExpr:
				id, ok := x.X.(*ast.Ident)
				if ok && pkg == "mcp" && id.Obj != nil && (id.Obj == receiver || serverLiteral(id.Obj)) {
					target = "mcp.Server." + x.Sel.Name
					break
				}
				if !ok || id.Obj != nil || imports[id.Name] == "" {
					return true
				}
				target = imports[id.Name] + "." + x.Sel.Name
			default:
				return true
			}
			g[caller] = append(g[caller], Edge{caller, target, file, fs.PositionFor(c.Pos(), false).Line, digest})
			return true
		})
	}
	return nil
}

func (g graph) shortest(from, to string) []Edge {
	seen := map[string]bool{from: true}
	queue := []string{from}
	paths := map[string][]Edge{}
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		for _, e := range g[name] {
			if seen[e.Callee] {
				continue
			}
			seen[e.Callee] = true
			next := append(append([]Edge{}, paths[name]...), e)
			if e.Callee == to {
				return next
			}
			paths[e.Callee] = next
			queue = append(queue, e.Callee)
		}
	}
	return nil
}
func (g graph) route(from, via, to string) []Edge {
	if via == "" {
		return g.shortest(from, to)
	}
	a, b := g.shortest(from, via), g.shortest(via, to)
	if len(a) == 0 || len(b) == 0 {
		return nil
	}
	return append(a, b...)
}

func serverLiteral(obj *ast.Object) bool {
	decl, ok := obj.Decl.(*ast.AssignStmt)
	if !ok || len(decl.Rhs) != 1 || len(decl.Lhs) != 1 {
		return false
	}
	addr, ok := decl.Rhs[0].(*ast.UnaryExpr)
	if !ok || addr.Op != token.AND {
		return false
	}
	lit, ok := addr.X.(*ast.CompositeLit)
	if !ok {
		return false
	}
	name, ok := lit.Type.(*ast.Ident)
	return ok && name.Name == "Server"
}
