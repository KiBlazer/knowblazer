package recall

import (
	"math"
	"regexp"
	"strings"

	"github.com/knowblazer/knowblazer/internal/textutil"
)

// ExperimentMode selects an explicit, isolated recall-answerability policy.
// An empty mode (or a nil ExperimentConfig) leaves production recall unchanged.
type ExperimentMode string

const (
	ExperimentB ExperimentMode = "B"
	ExperimentC ExperimentMode = "C"
	ExperimentD ExperimentMode = "D"
	ExperimentE ExperimentMode = "E"
)

// ExperimentConfig carries explicit parameters for a P0-02 experiment.
type ExperimentConfig struct {
	Mode              ExperimentMode
	MaxScoreThreshold float64
	AnchorMin         int
	AnchorCoverage    float64
	CommonDFFraction  float64
	EffectiveMin      int
	EffectiveCoverage float64
	Combine           string // "or" (default) or "and" for mode E
}

// AnchorDiagnostic records how one query anchor matched the best raw-top-five candidate.
type AnchorDiagnostic struct {
	Anchor     string
	Components []string
	FullBody   bool
	FullPath   bool
	SplitBody  bool
	SplitPath  bool
	Matched    bool
}

// ExperimentDiagnostics is private observation data and is never rendered into the recall pack.
type ExperimentDiagnostics struct {
	Mode                 string
	RawSelected          int
	Decision             string
	Reason               string
	FirstScore           float64
	MaxScore             float64
	AnchorCount          int
	AnchorsMatched       int
	AnchorCoverage       float64
	AnchorUnavailable    bool
	FullBodyHits         int
	FullPathHits         int
	SplitBodyHits        int
	SplitPathHits        int
	Anchors              []AnchorDiagnostic
	EffectiveTerms       int
	EffectiveMatched     int
	EffectiveCoverage    float64
	EffectiveUnavailable bool
	CReject              bool
	DReject              bool
}

type experimentCandidate struct {
	path  string
	body  string
	score float64
	freqs map[string]int
}

type anchorSpec struct {
	Normalized string
	Components []string
}

var anchorPattern = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9_.:/\-+]*`)

func extractAnchors(task string) []anchorSpec {
	matches := anchorPattern.FindAllString(task, -1)
	seen := map[string]bool{}
	var out []anchorSpec
	for _, raw := range matches {
		norm := strings.ToLower(strings.TrimRight(raw, ".:/-"))
		if len(norm) < 2 || seen[norm] {
			continue
		}
		seen[norm] = true
		out = append(out, anchorSpec{Normalized: norm, Components: textutil.Tokenize(norm)})
	}
	return out
}

func anchorMatches(spec anchorSpec, cand experimentCandidate) AnchorDiagnostic {
	a := AnchorDiagnostic{Anchor: spec.Normalized, Components: spec.Components}
	bodyLower := strings.ToLower(cand.body)
	pathLower := strings.ToLower(cand.path)
	bodyTokens := textutil.TokenSet(cand.body)
	pathTokens := textutil.TokenSet(cand.path)
	hasSeparator := strings.ContainsAny(spec.Normalized, "_.:/-+")
	if len(spec.Components) == 0 {
		a.FullBody = strings.Contains(bodyLower, spec.Normalized)
		a.FullPath = strings.Contains(pathLower, spec.Normalized)
	} else if len(spec.Components) == 1 && !hasSeparator {
		_, a.FullBody = bodyTokens[spec.Components[0]]
		_, a.FullPath = pathTokens[spec.Components[0]]
		a.SplitBody = a.FullBody
		a.SplitPath = a.FullPath
	} else {
		a.FullBody = strings.Contains(bodyLower, spec.Normalized)
		a.FullPath = strings.Contains(pathLower, spec.Normalized)
		bodyOK, pathOK := true, true
		for _, comp := range spec.Components {
			if _, ok := bodyTokens[comp]; !ok {
				bodyOK = false
			}
			if _, ok := pathTokens[comp]; !ok {
				pathOK = false
			}
		}
		a.SplitBody, a.SplitPath = bodyOK, pathOK
	}
	a.Matched = a.FullBody || a.FullPath || a.SplitBody || a.SplitPath
	return a
}

func termIDF(totalDocs, df int) float64 {
	if totalDocs <= 0 || df <= 0 {
		return 0
	}
	n := float64(totalDocs)
	d := float64(df)
	return math.Log(1.0 + (n-d+0.5)/(d+0.5))
}

func evaluateC(cfg *ExperimentConfig, anchors []anchorSpec, selected []experimentCandidate, diag *ExperimentDiagnostics) bool {
	minAnchors := cfg.AnchorMin
	if minAnchors <= 0 {
		minAnchors = 2
	}
	threshold := cfg.AnchorCoverage
	if threshold <= 0 {
		threshold = 0.5
	}
	diag.AnchorCount = len(anchors)
	if len(anchors) < minAnchors {
		diag.AnchorUnavailable = true
		return false
	}
	var best []AnchorDiagnostic
	bestMatched := -1
	for _, cand := range selected {
		details := make([]AnchorDiagnostic, len(anchors))
		matched := 0
		for i, spec := range anchors {
			details[i] = anchorMatches(spec, cand)
			if details[i].Matched {
				matched++
			}
		}
		if matched > bestMatched {
			bestMatched = matched
			best = details
		}
	}
	if best == nil {
		best = make([]AnchorDiagnostic, len(anchors))
		bestMatched = 0
	}
	diag.Anchors = best
	diag.AnchorsMatched = bestMatched
	diag.AnchorCoverage = float64(bestMatched) / float64(len(anchors))
	for _, a := range best {
		if !a.Matched {
			continue
		}
		if a.FullBody {
			diag.FullBodyHits++
		}
		if a.FullPath {
			diag.FullPathHits++
		}
		if a.SplitBody {
			diag.SplitBodyHits++
		}
		if a.SplitPath {
			diag.SplitPathHits++
		}
	}
	missing := len(anchors) - bestMatched
	if missing == 0 {
		return false
	}
	if missing == 1 {
		diag.setReasonIfEmpty("single_missing_protected")
		return false
	}
	return diag.AnchorCoverage < threshold
}

// reasonSetter is a tiny helper so evaluateC/evaluateD can leave the final reason
// to evaluateExperiment without duplicating branch logic.
func (d *ExperimentDiagnostics) setReasonIfEmpty(r string) {
	if d.Reason == "" {
		d.Reason = r
	}
}

func evaluateD(cfg *ExperimentConfig, taskTerms []string, selected []experimentCandidate, totalDocs int, docFreq map[string]int, diag *ExperimentDiagnostics) bool {
	fraction := cfg.CommonDFFraction
	if fraction <= 0 {
		fraction = 0.2
	}
	minTerms := cfg.EffectiveMin
	if minTerms <= 0 {
		minTerms = 2
	}
	threshold := cfg.EffectiveCoverage
	if threshold <= 0 {
		threshold = 0.6
	}
	if totalDocs <= 0 {
		diag.EffectiveUnavailable = true
		return false
	}
	var effective []string
	totalWeight := 0.0
	for _, term := range taskTerms {
		df := docFreq[term]
		if df <= 0 || float64(df)/float64(totalDocs) > fraction {
			continue
		}
		effective = append(effective, term)
		totalWeight += termIDF(totalDocs, df)
	}
	diag.EffectiveTerms = len(effective)
	if len(effective) < minTerms || totalWeight <= 0 {
		diag.EffectiveUnavailable = true
		return false
	}
	matched := map[string]bool{}
	for _, cand := range selected {
		for _, term := range effective {
			if cand.freqs[term] > 0 {
				matched[term] = true
			}
		}
	}
	matchedWeight := 0.0
	for _, term := range effective {
		if matched[term] {
			matchedWeight += termIDF(totalDocs, docFreq[term])
		}
	}
	diag.EffectiveMatched = len(matched)
	diag.EffectiveCoverage = matchedWeight / totalWeight
	missing := len(effective) - len(matched)
	if missing == 0 {
		return false
	}
	if missing == 1 {
		diag.setReasonIfEmpty("single_effective_missing_protected")
		return false
	}
	return diag.EffectiveCoverage < threshold
}

func evaluateExperiment(cfg *ExperimentConfig, rawQuery string, taskTerms []string, rawSelected int, selected []experimentCandidate, totalDocs int, docFreq map[string]int) ExperimentDiagnostics {
	diag := ExperimentDiagnostics{Mode: string(cfg.Mode), RawSelected: rawSelected}
	if rawSelected == 0 || len(selected) == 0 {
		diag.Decision = "empty"
		diag.Reason = "raw_empty"
		return diag
	}
	diag.FirstScore = selected[0].score
	for _, cand := range selected {
		if cand.score > diag.MaxScore {
			diag.MaxScore = cand.score
		}
	}
	reject := false
	switch cfg.Mode {
	case ExperimentB:
		threshold := cfg.MaxScoreThreshold
		if threshold > 0 && diag.MaxScore < threshold {
			reject = true
			diag.Reason = "max_score_below_threshold"
		} else {
			diag.Reason = "max_score_at_or_above_threshold"
		}
	case ExperimentC:
		anchors := extractAnchors(rawQuery)
		reject = evaluateC(cfg, anchors, selected, &diag)
		if diag.Reason == "" {
			if reject {
				diag.Reason = "anchor_coverage_below_threshold"
			} else if diag.AnchorUnavailable {
				diag.Reason = "anchors_unavailable"
			} else {
				diag.Reason = "anchor_coverage_met"
			}
		}
	case ExperimentD:
		reject = evaluateD(cfg, taskTerms, selected, totalDocs, docFreq, &diag)
		if diag.Reason == "" {
			if reject {
				diag.Reason = "effective_coverage_below_threshold"
			} else if diag.EffectiveUnavailable {
				diag.Reason = "effective_terms_unavailable"
			} else {
				diag.Reason = "effective_coverage_met"
			}
		}
	case ExperimentE:
		anchors := extractAnchors(rawQuery)
		cReject := evaluateC(cfg, anchors, selected, &diag)
		dReject := evaluateD(cfg, taskTerms, selected, totalDocs, docFreq, &diag)
		diag.CReject = cReject
		diag.DReject = dReject
		combine := strings.ToLower(cfg.Combine)
		if combine != "and" {
			combine = "or"
		}
		if combine == "and" {
			reject = cReject && dReject
		} else {
			reject = cReject || dReject
		}
		if reject {
			diag.Reason = "combined_reject"
		} else {
			diag.Reason = "combined_retain"
		}
		// The reason set by evaluateC/evaluateD is deliberately replaced by the combined
		// decision reason above so diagnostics identify the actual policy outcome.
	}
	if reject {
		diag.Decision = "reject"
	} else {
		diag.Decision = "retain"
	}
	return diag
}
