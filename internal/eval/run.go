package eval

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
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
	usage := "knowblazer eval --repo DIR --cases FILE --as-of RFC3339 [--split dev|holdout|all] [--format text|json] [--baseline JSON] [--redaction synthetic|manual|unspecified] [--manifest (private source list, cases optional)]"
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
		*format != "text" && *format != "json" ||
		*red != "synthetic" && *red != "manual" && *red != "unspecified" {
		return fail(invalid, usage)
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
		Algorithm:  AlgorithmBaseline, Evaluator: evaluatorIdentity(),
		Platform: runtime.GOOS + "/" + runtime.GOARCH + " " + runtime.Version(),
		MinScore: recall.DefaultMinScore, TopK: recall.TopK, SectionBytes: recall.MaxExperienceBytes, PackBytes: recall.MaxPackBytes,
		Files: len(s.Files), Sections: len(s.Bodies), Groups: map[string]Group{},
	}
	var times []int
	for round := 0; round <= 3; round++ {
		for _, c := range cases {
			if *split != "all" && c.Split != *split {
				continue
			}
			start := time.Now()
			tr := recall.Observe(*root, recall.Options{Task: c.Query, Project: c.Project}, now)
			elapsed := time.Since(start)
			if tr.Err != nil {
				return fail(tr.Err, "recall failed")
			}
			if round > 0 {
				times = append(times, int(elapsed))
			}
			if round == 1 {
				r.Rows = append(r.Rows, score(c, tr, s.IDs, s.Bodies))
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
