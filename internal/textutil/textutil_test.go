package textutil

import (
	"reflect"
	"sort"
	"testing"
)

func TestTokenize(t *testing.T) {
	tests := []struct {
		input string
		want  []string
	}{
		{
			input: "Deploy smoke tests",
			want:  []string{"deploy", "smoke", "tests"},
		},
		{
			input: "Plane部署",
			want:  []string{"plane", "部署", "部", "署"},
		},
		{
			input: "排查Docker问题",
			want:  []string{"docker", "排查", "排", "查", "问题", "问", "题"},
		},
	}

	for _, tt := range tests {
		got := Tokenize(tt.input)
		sort.Strings(got)
		sort.Strings(tt.want)
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("Tokenize(%q) = %v, want %v", tt.input, got, tt.want)
		}
	}
}

func TestTermFrequencies(t *testing.T) {
	counts, total := TermFrequencies("deploy deploy smoke")
	if counts["deploy"] != 2 {
		t.Errorf("counts['deploy'] = %d, want 2", counts["deploy"])
	}
	if counts["smoke"] != 1 {
		t.Errorf("counts['smoke'] = %d, want 1", counts["smoke"])
	}
	if total != 3 {
		t.Errorf("total = %d, want 3", total)
	}
}

func TestSummarize(t *testing.T) {
	tests := []struct {
		name string
		text string
		want string
	}{
		{"skips front matter and headings", "---\ntitle: \"Memory\"\n---\n\n# Memory\n\nDeploys need smoke tests. Then verify queues.\n", "Deploys need smoke tests"},
		{"skips source lines", "### Memory\n\nSource: `experience/auto/x.md`\n\nRollback needs a documented window。第二句不取。\n", "Rollback needs a documented window"},
		{"strips list marker", "- Run smoke tests after deploy\n", "Run smoke tests after deploy"},
		{"empty body", "---\ntitle: \"x\"\n---\n\n# Memory\n\n", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Summarize(tt.text, 60); got != tt.want {
				t.Fatalf("Summarize() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSummarizeTruncates(t *testing.T) {
	got := Summarize("abc中文def主句很长很长很长很长很长很长很长很长很长很长很长很长", 10)
	if len([]rune(got)) != 11 { // 10 runes + ellipsis
		t.Fatalf("Summarize() = %q, want 10 runes plus ellipsis", got)
	}
}

func TestJaccard(t *testing.T) {
	a := TokenSet("Deploy requires smoke tests before release")
	b := TokenSet("Deploy requires smoke tests after rollback")
	got := Jaccard(a, b)
	if got < 0.49 || got > 0.51 {
		t.Fatalf("Jaccard() = %v, want ~0.5", got)
	}
	if Jaccard(a, TokenSet("")) != 0 {
		t.Fatal("Jaccard() with empty set must be 0")
	}
}

func TestIsGenericTitle(t *testing.T) {
	for _, title := range []string{"", "Memory", "memory", "Note", "knowblazer-remember-123"} {
		if !IsGenericTitle(title) {
			t.Fatalf("IsGenericTitle(%q) = false, want true", title)
		}
	}
	for _, title := range []string{"Deploy smoke tests", "Knowblazer MCP surface"} {
		if IsGenericTitle(title) {
			t.Fatalf("IsGenericTitle(%q) = true, want false", title)
		}
	}
}

func TestSlug(t *testing.T) {
	if got := Slug("Deploy smoke tests!"); got != "deploy-smoke-tests" {
		t.Fatalf("Slug() = %q", got)
	}
	if got := Slug("微信小程序支付配置"); got != "微信小程序支付配置" {
		t.Fatalf("Slug() = %q, want CJK preserved", got)
	}
}
