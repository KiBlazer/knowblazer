package capture

import (
	"strings"
	"testing"

	"github.com/knowblazer/knowblazer/internal/govern"
)

func TestRecordMarkdown(t *testing.T) {
	plain, err := (Record{}).Markdown("one\n\ntwo")
	if err != nil || plain != "# Memory\n\none\n\ntwo\n" {
		t.Fatal(err, plain)
	}
	for _, kind := range []string{"lesson", "decision", "failure", "verification"} {
		t.Run(kind, func(t *testing.T) {
			r := Record{Kind: kind, When: "部署支付服务", Verify: "go test ./...", Reference: "docs/checks.md"}
			s, err := r.Markdown("先执行冒烟测试")
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := govern.ClusterProject(s); ok {
				t.Fatal("structured memory must stay intact")
			}
			for _, field := range []string{"memory_kind: " + kind, "When: 部署支付服务", "先执行冒烟测试", "Verify: go test ./...", "Reference: docs/checks.md"} {
				if !strings.Contains(s, field) {
					t.Fatal(field)
				}
			}
		})
	}
}

func TestInvalidRecord(t *testing.T) {
	for _, r := range []Record{{Kind: "lesson"}, {When: "orphan"}, {Kind: "invalid", When: "always"}, {Kind: "verification", When: "deploy"}, {Kind: "failure", When: "x\n# header"}, {Kind: "lesson", When: "deploy", Reference: "\u2028"}, {Kind: "decision", When: " ", Verify: "x"}, {Kind: "decision", When: "deploy", Verify: "x\rhidden"}} {
		if s, err := r.Markdown("internal example"); err == nil || s != "" || strings.Contains(err.Error(), "internal example") {
			t.Fatal(r, err)
		}
	}
	if _, err := (Record{Kind: "lesson", When: "deploy"}).Markdown("x\n\n## injected"); err == nil {
		t.Fatal("multiline record accepted")
	}
}
