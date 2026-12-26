package recall

import (
	"bytes"
	"strings"
	"testing"
)

func TestTrialRollback(t *testing.T) {
	root := expRoot(t, map[string]string{"experience/sample.md": "ocean message"})
	opts := Options{Task: "ocean"}
	var log bytes.Buffer
	t.Setenv("KNOWBLAZER_RECALL_TRIAL_JSON", "private-invalid")
	if pack, err := GenerateTrialAware(root, opts, &log); err == nil || len(pack) > 0 || strings.Contains(err.Error(), "private-invalid") {
		t.Fatal("invalid profile must fail without echo")
	}
	t.Setenv("KNOWBLAZER_RECALL_TRIAL_JSON", "")
	if pack, err := GenerateTrialAware(root, opts, &log); err != nil || !bytes.Contains(pack, []byte("ocean message")) || log.Len() != 0 {
		t.Fatal("default must be silent and baseline-compatible")
	}
}
