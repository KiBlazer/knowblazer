package main

import (
	"encoding/json"
	"testing"
)

func TestBranch(t *testing.T) {
	src := []byte(`package mcp
 import cap "github.com/knowblazer/knowblazer/internal/capture"
 func Serve(){ handle() }
 func handle(){
 switch name{
 case "knowblazer_a":cap.Run()
 case "knowblazer_b":cap.Run()
 }
 }
 func Shadow(cap X){cap.Run()}
 func Nested(){_ = func(){cap.Run()}}
 `)
	for _, method := range []string{"knowblazer_b", "knowblazer_missing"} {
		g := graph{}
		if err := g.add("mcp", "mcp.go", src, method); err != nil {
			t.Fatal(err)
		}
		edges := g.route("mcp.Serve", "mcp.handle", "capture.Run")
		if method == "knowblazer_b" {
			if len(edges) != 2 || edges[1].Line != 7 || len(edges[1].SHA256) != 64 {
				t.Fatal(edges)
			}
		} else if len(edges) != 0 {
			t.Fatal(edges)
		}
		if len(g["mcp.Shadow"])+len(g["mcp.Nested"]) > 0 {
			t.Fatal(g)
		}
	}
}
func TestCyclesAndMissingWaypoints(t *testing.T) {
	g := graph{"a": {{Callee: "b"}}, "b": {{Callee: "a"}, {Callee: "c"}}}
	if len(g.route("a", "b", "c")) != 2 || len(g.route("a", "x", "c")) != 0 || len(g.shortest("a", "d")) != 0 {
		t.Fatal(g)
	}
}
func TestScope(t *testing.T) {
	p := packet{Commit: "a", Scope: "one"}
	data, _ := json.Marshal(p)
	p.Scope = "two"
	if verify(p, data) == nil {
		t.Fatal("stale scope accepted")
	}
}

func TestServerReceiver(t *testing.T) {
	src := []byte(`package mcp
 type Server struct{}
 func Serve(){s:=&Server{};s.handle()}
 func(s *Server)handle(){switch method{case "ping": return;default:s.directToolResult()}}
 func(s *Server)directToolResult(){switch method{case "knowblazer_x":remember()}}
 func remember(){}
 `)
	g := graph{}
	if err := g.add("mcp", "mcp.go", src, "knowblazer_x"); err != nil {
		t.Fatal(err)
	}
	if edges := g.route("mcp.Serve", "mcp.Server.handle", "mcp.remember"); len(edges) != 3 {
		t.Fatal(edges)
	}
}

func TestSnapshotScopeBinding(t *testing.T) {
	d := t.TempDir()
	if _, err := inspect(d, "bad", "x", "", "mcp.Serve", "", "", ""); err == nil {
		t.Fatal("missing endpoint accepted")
	}
	if _, err := inspect(d, "bad", "x", "", "cli.Run", "", "capture.Markdown", "knowblazer_context"); err == nil {
		t.Fatal("invalid method context")
	}
}
