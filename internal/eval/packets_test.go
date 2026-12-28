package eval

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/knowblazer/knowblazer/internal/recall"
)

func TestBlindPackets(t *testing.T) {
	args := []string{"--repo", "testdata/sectionholdout/snapshot", "--cases", "testdata/sectionholdout/cases.jsonl", "--as-of", "2026-12-27T12:00:00+08:00", "--split", "all", "--format", "packets"}
	for _, flags := range [][]string{nil, {"--redaction", "manual"}, {"--redaction", "synthetic", "--manifest"}, {"--redaction", "synthetic", "--baseline", "missing"}} {
		if code, out, _ := runRaw(t, append(args, flags...)...); code != 2 || len(out) > 0 {
			t.Fatal(flags)
		}
	}
	code, out, err := runRaw(t, append(args, "--redaction", "synthetic")...)
	var packets []map[string]json.RawMessage
	if code != 0 || json.Unmarshal(out, &packets) != nil || len(packets) != 24 {
		t.Fatal(code, err)
	}
	for _, p := range packets {
		if len(p) != 3 || p["query"] == nil || p["project"] == nil || p["sources"] == nil {
			t.Fatal("unexpected disclosure")
		}
	}
}
func TestPacketOnlyVisibleBody(t *testing.T) {
	tr := &recall.Trace{Display: []string{"y", "x", "z"}, Visible: map[string]string{"y": "first", "x": "part"}, Bodies: map[string]string{"x": "part SECRET", "z": "SECRET"}}
	p := makePacket(Case{Query: "query", Reason: "SECRET", ID: "SECRET"}, tr, map[string]string{"y": "A", "x": "B", "z": "C"})
	raw, _ := json.Marshal(p)
	if strings.Contains(string(raw), "SECRET") || len(p.Sources) != 2 || p.Sources[0].ID != "A" || p.Sources[1].Text != "part" {
		t.Fatal(string(raw))
	}
}

func TestFactFixtureProvenance(t *testing.T) {
	for _, name := range []string{"factholdout", "factconfirm", "sectionholdout"} {
		t.Run(name, func(t *testing.T) {
			root := "testdata/" + name + "/"
			raw, err := os.ReadFile(root + "cases.jsonl")
			if err != nil {
				t.Fatal(err)
			}
			cases, ok := labels(raw, nil)
			if !ok || len(cases) != 24 {
				t.Fatal("expected 24 distinct valid cases")
			}
			now, err := time.Parse(time.RFC3339, "2026-12-27T12:00:00+08:00")
			if err != nil {
				t.Fatal(err)
			}
			snap, err := freeze(root+"snapshot", now, cases)
			if err != nil {
				t.Fatal(err)
			}
			if _, ok := labels(raw, snap.Bodies); !ok {
				t.Fatal("case references do not match snapshot")
			}
			raw, err = os.ReadFile(root + "values.json")
			var values map[string][]string
			if err != nil || json.Unmarshal(raw, &values) != nil || len(values) != 16 {
				t.Fatal("invalid literal keys", err)
			}
			topics := map[string]bool{}
			negatives := 0
			for _, c := range cases {
				if topics[c.Topic] || c.Split != "holdout" {
					t.Fatal("invalid topic or split", c.ID)
				}
				topics[c.Topic] = true
				if len(c.Accept) == 0 {
					negatives++
					if len(values[c.ID]) != 0 {
						t.Fatal("answer supplied on negative", c.ID)
					}
					continue
				}
				if len(values[c.ID]) == 0 {
					t.Fatal("missing answer", c.ID)
				}
				for _, value := range values[c.ID] {
					if strings.TrimSpace(value) == "" || !strings.Contains(snap.Bodies[c.Accept[0].Ref], value) {
						t.Fatal("value not present", c.ID)
					}
				}
			}
			if negatives != 8 {
				t.Fatal("expected eight negative cases")
			}
		})
	}
}
