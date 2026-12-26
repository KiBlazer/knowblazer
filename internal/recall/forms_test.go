package recall

import (
	"math/rand"
	"strings"
	"testing"
)

func TestFieldForms(t *testing.T) {
	old := func(text string) map[string]bool {
		m := map[string]bool{}
		for _, x := range m2Token.FindAllStringIndex(text, -1) {
			_, full := splitTokenComponents(text[x[0]:x[1]])
			if len(full) >= 4 {
				m[full] = true
			}

		}
		return m
	}
	chars := []rune("abCD09_-中英文测试，。！？、；：（）【】「」…—/\\@#$%^&*+=|~`'\"<>[]{}")
	r := rand.New(rand.NewSource(20240524))
	for n := 0; n < 300; n++ {
		var sb strings.Builder
		for i, k := 0, r.Intn(80); i < k; i++ {
			sb.WriteRune(chars[r.Intn(len(chars))])
		}
		text := sb.String() + " Δ" + strings.Repeat("Ab_c-D9", n%30) + " endCase234"
		got, want := fieldForms(text), old(text)
		if len(got) != len(want) {
			t.Fatalf("len %q: got %v want %v", text, got, want)
		}
		for k := range want {
			if !got[k] {
				t.Fatalf("missing %q in %q: got %v want %v", k, text, got, want)
			}
		}
	}
}
