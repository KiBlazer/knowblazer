package recall

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// Pin the reviewed configuration, including its dictionary, without shipping
// private files. Only the process operator can opt in, never an MCP request.
const trialConfigSHA256 = "70822f7d5c32102b10134ebf90505b7169d7189f76eaa501d9861739238af426"

// GenerateTrialAware is the CLI/MCP entry point. Offline evaluation never reads
// this environment variable. Unset it and restart the process to roll back.
func GenerateTrialAware(root string, opts Options, log io.Writer) ([]byte, error) {
	raw := os.Getenv("KNOWBLAZER_RECALL_TRIAL_JSON")
	if raw == "" {
		return Generate(root, opts)
	}
	start := time.Now()
	data := []byte(strings.TrimSpace(raw))
	if fmt.Sprintf("%x", sha256.Sum256(data)) != trialConfigSHA256 {
		return nil, errors.New("invalid recall trial profile; unset KNOWBLAZER_RECALL_TRIAL_JSON to roll back")
	}
	cfg, err := ParseMatchConfig(data)
	if err != nil {
		return nil, errors.New("invalid recall trial configuration")
	}
	cfg.BaselineGate = true
	cfg.SuppressSuperseded = true
	cfg.Corrections = true
	opts.Match = cfg
	opts.Experiment = &ExperimentConfig{Mode: ExperimentB, MaxScoreThreshold: 28}
	tr := newTrace(start)
	pack, err := generate(root, opts, tr)
	if err != nil {
		return nil, err
	}
	if tr.Err != nil {
		return nil, errors.New("recall trial input unavailable")
	}
	if log != nil {
		corrected := 0
		if tr.Match != nil {
			corrected = tr.Match.Corrected
		}
		fmt.Fprintf(log, "recall_trial algorithm=%s selected=%d corrected=%d clipped=%t elapsed_us=%d\n", cfg.Algorithm(true), len(tr.Ranked), corrected, tr.PackClipped, time.Since(start).Microseconds())
	}
	return pack, nil
}
