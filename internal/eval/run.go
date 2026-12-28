package eval

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"sort"
	"time"

	"github.com/knowblazer/knowblazer/internal/recall"
)

type Percentiles struct{ N, P50, P95 int }

func pct(a []int) Percentiles {
	sort.Ints(a)
	n := len(a)
	return Percentiles{n, a[(50*n+99)/100-1], a[(95*n+99)/100-1]}
}

type Group struct {
	Count    int
	Rates    map[string]Rate
	Costs    map[string]Percentiles
	Failures map[string][]string
}

func group(rows []Row) Group {
	g := Group{len(rows), summary(rows), map[string]Percentiles{}, map[string][]string{}}
	for k := range rows[0].Costs {
		var a []int
		for _, r := range rows {
			a = append(a, r.Costs[k])
		}
		g.Costs[k] = pct(a)
	}
	for _, r := range rows {
		for k, v := range map[string]bool{"miss": r.Answered && r.Rank == 0, "false_positive": !r.Answered && !r.Rejected, "exposure": r.Exposed, "lost": r.Rank > 0 && !r.Retained} {
			if v {
				g.Failures[k] = append(g.Failures[k], r.ID)
			}
		}
	}
	return g
}

type Conditions struct{ Schema, Scoring, Snapshot, Cases, AsOf, Split, Redaction string }
type Change struct {
	ID, Direction          string
	Before, After          int
	OldMetrics, NewMetrics map[string]float64
}
type Report struct {
	Conditions
	Algorithm, Evaluator, Platform                          string
	MinScore                                                float64
	TopK, SectionBytes, PackBytes, Files, Sections, Samples int
	Tokens                                                  *int
	LatencyNS                                               Percentiles
	Rows                                                    []Row
	Groups                                                  map[string]Group
	Changes                                                 []Change
	Directions                                              map[string][]string
}

type experimentDiagRow struct {
	ID string
	recall.ExperimentDiagnostics
}

type matchDiagRow struct {
	ID string
	recall.MatchDiagnostics
}

type experimentDiagFile struct {
	Algorithm   string
	Config      *recall.ExperimentConfig
	Rows        []experimentDiagRow
	MatchConfig *recall.MatchConfig `json:",omitempty"`
	MatchRows   []matchDiagRow      `json:",omitempty"`
}

func reportAlgorithm(exp *recall.ExperimentConfig, match *recall.MatchConfig) string {
	if match != nil {
		return match.Algorithm(exp != nil && exp.Mode == recall.ExperimentB)
	}
	if exp != nil {
		return experimentAlgorithm(exp) + "+scope-v1"
	}
	return AlgorithmBaseline
}

func experimentAlgorithm(exp *recall.ExperimentConfig) string {
	if exp == nil {
		return AlgorithmBaseline
	}
	switch exp.Mode {
	case recall.ExperimentB:
		return fmt.Sprintf("P0-02-B-maxscore-%.6g-v1", exp.MaxScoreThreshold)
	case recall.ExperimentC:
		return fmt.Sprintf("P0-02-C-min%d-cov%.6g-v1", exp.AnchorMin, exp.AnchorCoverage)
	case recall.ExperimentD:
		return fmt.Sprintf("P0-02-D-df%.6g-emin%d-ecov%.6g-v1", exp.CommonDFFraction, exp.EffectiveMin, exp.EffectiveCoverage)
	case recall.ExperimentE:
		combine := exp.Combine
		if combine != "and" {
			combine = "or"
		}
		return fmt.Sprintf("P0-02-E-%s-c(min%d,cov%.6g)-d(df%.6g,emin%d,ecov%.6g)-v1", combine, exp.AnchorMin, exp.AnchorCoverage, exp.CommonDFFraction, exp.EffectiveMin, exp.EffectiveCoverage)
	default:
		return "P0-02-unknown"
	}
}

func buildExperiment(mode string, maxScore float64, anchorMin int, anchorCoverage float64, commonDF float64, effectiveMin int, effectiveCoverage float64, combine string) (*recall.ExperimentConfig, error) {
	if mode == "" || mode == "off" {
		return nil, nil
	}
	if combine != "or" && combine != "and" {
		return nil, fmt.Errorf("invalid experiment combine")
	}
	exp := &recall.ExperimentConfig{Mode: recall.ExperimentMode(mode), MaxScoreThreshold: maxScore, AnchorMin: anchorMin, AnchorCoverage: anchorCoverage, CommonDFFraction: commonDF, EffectiveMin: effectiveMin, EffectiveCoverage: effectiveCoverage, Combine: combine}
	switch exp.Mode {
	case recall.ExperimentB:
		if maxScore <= 0 {
			return nil, fmt.Errorf("invalid experiment max score threshold")
		}
	case recall.ExperimentC:
		if anchorMin < 1 || anchorCoverage <= 0 || anchorCoverage > 1 {
			return nil, fmt.Errorf("invalid experiment anchor parameters")
		}
	case recall.ExperimentD:
		if commonDF <= 0 || commonDF > 1 || effectiveMin < 1 || effectiveCoverage <= 0 || effectiveCoverage > 1 {
			return nil, fmt.Errorf("invalid experiment effective term parameters")
		}
	case recall.ExperimentE:
		if anchorMin < 1 || anchorCoverage <= 0 || anchorCoverage > 1 || commonDF <= 0 || commonDF > 1 || effectiveMin < 1 || effectiveCoverage <= 0 || effectiveCoverage > 1 {
			return nil, fmt.Errorf("invalid experiment combined parameters")
		}
	default:
		return nil, fmt.Errorf("invalid experiment mode")
	}
	return exp, nil
}

func compare(r *Report, b []byte) bool {
	return compareReport(r, b) == nil
}

func Run(args []string, out, stderr io.Writer) int {
	fs := flag.NewFlagSet("eval", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	root := fs.String("repo", "", "")
	file := fs.String("cases", "", "")
	date := fs.String("as-of", "", "")
	split := fs.String("split", "dev", "")
	format := fs.String("format", "text", "")
	base := fs.String("baseline", "", "")
	manifest := fs.Bool("manifest", false, "")
	red := fs.String("redaction", "unspecified", "")
	experimentMode := fs.String("experiment", "", "")
	expMaxScore := fs.Float64("exp-max-score", 0, "")
	expAnchorMin := fs.Int("exp-anchor-min", 2, "")
	expAnchorCoverage := fs.Float64("exp-anchor-coverage", 0.5, "")
	expCommonDF := fs.Float64("exp-common-df", 0.2, "")
	expEffectiveMin := fs.Int("exp-effective-min", 2, "")
	expEffectiveCoverage := fs.Float64("exp-effective-coverage", 0.6, "")
	expCombine := fs.String("exp-combine", "or", "")
	diagnostics := fs.String("diagnostics", "", "")
	matchConfig := fs.String("match-config", "", "")
	order := fs.String("source-order", "", "")
	sectionGate := fs.String("section-gate", "", "")
	supportGate := fs.Bool("support-gate", false, "")
	baselineGate := fs.Bool("baseline-gate", false, "")
	corrections := fs.Bool("explicit-corrections", false, "")
	suppress := fs.Bool("suppress-superseded", false, "")
	usage := "knowblazer eval --repo DIR --cases FILE --as-of RFC3339 [--split dev|holdout|all] [--format text|json|packets] [--baseline JSON] [--redaction synthetic|manual|unspecified] [--manifest (private source list, cases optional)] [--experiment off|B|C|D|E --exp-*] [--match-config FILE [--source-order soft50|soft80|score] [--baseline-gate [--support-gate] | --section-gate strict|hybrid|guarded] [--suppress-superseded [--explicit-corrections]]] [--diagnostics FILE]"
	fail := func(e error, msg string) int {
		fmt.Fprintln(stderr, "eval:", msg)
		if e == invalid {
			return 2
		}
		return 1
	}
	err := fs.Parse(args)
	if err == flag.ErrHelp {
		fmt.Fprintln(out, usage)
		return 0
	}
	now, e := time.Parse(time.RFC3339, *date)
	_, offset := now.Zone()
	now = now.In(time.FixedZone("", offset))
	emptyPath := false
	fs.Visit(func(f *flag.Flag) {
		if f.Value.String() == "" {
			emptyPath = true
		}
	})
	if emptyPath || err != nil || fs.NArg() != 0 || e != nil || *root == "" || !*manifest && *file == "" || *manifest && *base != "" ||
		*split != "dev" && *split != "all" && *split != "holdout" ||
		*format != "text" && *format != "json" && *format != "packets" ||
		*format == "packets" && (*red != "synthetic" || *manifest || *base != "" || *diagnostics != "") ||
		*red != "synthetic" && *red != "manual" && *red != "unspecified" {
		return fail(invalid, usage)
	}
	exp, expErr := buildExperiment(*experimentMode, *expMaxScore, *expAnchorMin, *expAnchorCoverage, *expCommonDF, *expEffectiveMin, *expEffectiveCoverage, *expCombine)
	if expErr != nil {
		return fail(invalid, "invalid experiment option")
	}
	var matchCfg *recall.MatchConfig
	if *matchConfig != "" {
		cfgBytes, readErr := read(*matchConfig)
		if readErr != nil {
			return fail(readErr, "match config read failed")
		}
		matchCfg, readErr = recall.ParseMatchConfig(cfgBytes)
		if readErr != nil {
			return fail(invalid, "invalid match config")
		}
	}
	if matchCfg != nil && exp != nil && (exp.Mode != recall.ExperimentB || exp.MaxScoreThreshold != 28) {
		return fail(invalid, "unsupported match config experiment combination")
	}
	if !recall.SourceOrder(*order).Valid() {
		return fail(invalid, "invalid source order")
	}
	if (*baselineGate || *corrections || *suppress || *order != "") && matchCfg == nil {
		return fail(invalid, "matching policies require --match-config")
	}
	if *sectionGate != "" && (matchCfg == nil || exp != nil) {
		return fail(invalid, "--section-gate requires --match-config without group experiments")
	}
	if *supportGate && !*baselineGate {
		return fail(invalid, "--support-gate requires --baseline-gate")
	}
	if *baselineGate && exp == nil {
		return fail(invalid, "--baseline-gate requires B at 28")
	}
	if matchCfg != nil {
		matchCfg.SourceOrder = recall.SourceOrder(*order)
		matchCfg.SectionGate = *sectionGate
		matchCfg.SupportGate = *supportGate
		matchCfg.BaselineGate = *baselineGate
		matchCfg.SuppressSuperseded = *suppress
		matchCfg.Corrections = *corrections
		if err := matchCfg.Validate(); err != nil {
			if *sectionGate != "" {
				return fail(invalid, err.Error())
			}
			return fail(invalid, "invalid correction policy")
		}
	}
	if *diagnostics != "" && exp == nil && matchCfg == nil {
		return fail(invalid, "diagnostics requires experiment or match config")
	}
	var data, prior []byte
	var cases []Case
	var ok bool
	if *base != "" {
		prior, e = read(*base)
		if e != nil {
			return fail(e, "baseline read failed")
		}
	}
	if *file != "" {
		data, e = read(*file)
		if e != nil {
			return fail(e, "cases read failed")
		}
		cases, ok = labels(data, nil)
		if !ok {
			return fail(invalid, "invalid case fields or split")
		}
	}
	s, e := freeze(*root, now, cases)
	if e != nil {
		return fail(e, "unsafe or unreadable snapshot")
	}
	if *manifest {
		if json.NewEncoder(out).Encode(s.Manifest) != nil {
			return 1
		}
		return 0
	}
	if _, ok = labels(data, s.Bodies); !ok {
		return fail(invalid, "invalid source or evidence")
	}
	r := Report{
		Conditions: Conditions{ReportSchema, ScoringVersion, s.Hash, digest(data), *date, *split, *red},
		Algorithm:  reportAlgorithm(exp, matchCfg), Evaluator: evaluatorIdentity(),
		Platform: runtime.GOOS + "/" + runtime.GOARCH + " " + runtime.Version(),
		MinScore: recall.DefaultMinScore, TopK: recall.TopK, SectionBytes: recall.MaxExperienceBytes, PackBytes: recall.MaxPackBytes,
		Files: len(s.Files), Sections: len(s.Bodies), Groups: map[string]Group{},
	}
	var packets []factPacket
	var times []int
	var diagRows []experimentDiagRow
	var matchRows []matchDiagRow
	for round := 0; round <= 3; round++ {
		for _, c := range cases {
			if *split != "all" && c.Split != *split {
				continue
			}
			start := time.Now()
			tr := recall.Observe(*root, recall.Options{Task: c.Query, Project: c.Project, Experiment: exp, Match: matchCfg}, now)
			elapsed := time.Since(start)
			if tr.Err != nil {
				return fail(tr.Err, "recall failed")
			}
			if round > 0 {
				times = append(times, int(elapsed))
			}
			if round == 1 {
				if *format == "packets" {
					packets = append(packets, makePacket(c, tr, s.IDs))
				}
				r.Rows = append(r.Rows, score(c, tr, s.IDs, s.Bodies))
				if exp != nil && tr.Experiment != nil {
					diagRows = append(diagRows, experimentDiagRow{ID: c.ID, ExperimentDiagnostics: *tr.Experiment})
				}
				if matchCfg != nil && tr.Match != nil {
					matchRows = append(matchRows, matchDiagRow{ID: c.ID, MatchDiagnostics: *tr.Match})
				}
			}
		}
	}
	r.Samples = len(r.Rows)
	if r.Samples == 0 {
		return fail(invalid, "empty split")
	}
	end, e := freeze(*root, now, cases)
	if e != nil || end.Hash != s.Hash {
		return fail(e, "snapshot changed or unreadable")
	}
	if *format == "packets" {
		if json.NewEncoder(out).Encode(packets) != nil {
			return 1
		}
		return 0
	}
	r.LatencyNS = pct(times)
	groups := map[string][]Row{"overall": r.Rows}
	for _, row := range r.Rows {
		for _, k := range []string{row.Split, row.Scenario, row.Split + "/" + row.Scenario} {
			groups[k] = append(groups[k], row)
		}
	}
	for k, rows := range groups {
		r.Groups[k] = group(rows)
	}
	if *base != "" {
		if err := compareReport(&r, prior); err != nil {
			return fail(invalid, "incompatible baseline: "+err.Error())
		}
	}
	if diagnostics != nil && *diagnostics != "" {
		payload, err := json.Marshal(experimentDiagFile{Algorithm: r.Algorithm, Config: exp, Rows: diagRows, MatchConfig: matchCfg, MatchRows: matchRows})
		if err != nil {
			return fail(err, "diagnostics encoding failed")
		}
		if err := os.WriteFile(*diagnostics, payload, 0o600); err != nil {
			return fail(err, "diagnostics write failed")
		}
	}
	var buf bytes.Buffer
	if *format == "json" {
		if json.NewEncoder(&buf).Encode(r) != nil {
			return fail(nil, "encoding failed")
		}
	} else {
		render(&buf, r)
	}
	if _, e = buf.WriteTo(out); e != nil {
		return fail(e, "output failed")
	}
	return 0
}

func render(w io.Writer, r Report) {
	fmt.Fprintf(w, "%+v\nalgorithm=%s evaluator=%s platform=%s files=%d sections=%d threshold=%g top=%d limits=%d/%d tokens=N/A latency(ns)=%+v\n", r.Conditions, r.Algorithm, r.Evaluator, r.Platform, r.Files, r.Sections, r.MinScore, r.TopK, r.SectionBytes, r.PackBytes, r.LatencyNS)
	var keys []string
	for k := range r.Groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		g := r.Groups[k]
		fmt.Fprintf(w, "%s n=%d ", k, g.Count)
		for _, m := range metricNames {
			a := g.Rates[m]
			v := "N/A"
			if a.Value != nil {
				v = fmt.Sprintf("%.5f", *a.Value)
			}
			fmt.Fprintf(w, "%s=%s(%g/%d) ", m, v, a.Sum, a.N)
		}
		fmt.Fprintf(w, "cost=%+v failures=%v\n", g.Costs, g.Failures)
	}
	for _, row := range r.Rows {
		row.Candidates = nil
		fmt.Fprintf(w, "%+v\n", row)
	}
	if r.Directions != nil {
		fmt.Fprintln(w, r.Directions)
		for _, c := range r.Changes {
			fmt.Fprintf(w, "%+v\n", c)
		}
	}
}
