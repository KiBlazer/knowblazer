package mcp

import (
	"bytes"
	"github.com/knowblazer/knowblazer/internal/repo"
	"strings"
	"testing"
)

func TestProjectRoundTrip(t *testing.T) {
	r := t.TempDir()
	if err := repo.Init(r); err != nil {
		t.Fatal(err)
	}
	call := func(method, params string) string {
		var b bytes.Buffer
		if e := Serve(r, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"knowblazer_`+method+`","params":`+params+`}`+"\n"), &b); e != nil {
			t.Fatal(e)
		}
		if strings.Contains(b.String(), `"error":`) {
			t.Fatal(b.String())
		}
		return b.String()
	}
	for _, p := range []string{"atlas", "beacon"} {
		call("remember", `{"project":"`+p+`","text":"Orchid release rollout check smoke test configuration pipeline `+p+`only"}`)
	}
	for _, p := range []string{"atlas", "beacon"} {
		v := call("context", `{"project":"`+p+`","task":"Orchid release rollout check smoke test configuration pipeline"}`)
		if !strings.Contains(v, p+"only") || strings.Contains(v, "atlasonly") && strings.Contains(v, "beacononly") {
			t.Errorf("wrong scope %s", v)
		}
	}
}
