package recall

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/knowblazer/knowblazer/internal/bm25"
	"github.com/knowblazer/knowblazer/internal/govern"
	"github.com/knowblazer/knowblazer/internal/projectmap"
	"github.com/knowblazer/knowblazer/internal/textutil"
)

const (
	maxPackBytes       = MaxPackBytes
	MaxPackBytes       = 20 * 1024
	MaxExperienceBytes = 8 * 1024
	TopK               = 5
	DefaultMinScore    = 0.15
)

type Options struct {
	Task       string
	Project    string
	MinScore   float64
	Explain    bool
	History    bool
	Brief      bool
	Selective  bool
	Pointer    bool
	Evidence   string
	Experiment *ExperimentConfig
	Match      *MatchConfig
}

type ExplainCandidate struct {
	Path       string
	Breadcrumb string
	Score      float64
	Priority   int
	Admitted   bool
}

type Diagnostics struct {
	Terms       []string
	MinScore    float64
	TotalScored int
	Candidates  []ExplainCandidate
}

func Generate(repoRoot string, opts Options) ([]byte, error) {
	return generate(repoRoot, opts, nil)
}

type traceSection struct {
	content string
	body    string
}

// Trace contains private text. Only anonymized measurements belong in reports.
type Trace struct {
	Now             time.Time
	Pack            []byte
	Ranked, Display []string
	Bodies, Visible map[string]string
	Candidates      map[string]ExplainCandidate
	Clipped         map[string]bool
	PackClipped     bool
	Err             error
	Experiment      *ExperimentDiagnostics
	Match           *MatchDiagnostics
	sections        map[string]traceSection
}

func newTrace(now time.Time) *Trace {
	return &Trace{Now: now, Bodies: map[string]string{}, Visible: map[string]string{}, Candidates: map[string]ExplainCandidate{}, Clipped: map[string]bool{}, sections: map[string]traceSection{}}
}

func ensureTrace(tr *Trace) {
	if tr.Bodies == nil {
		tr.Bodies = map[string]string{}
	}
	if tr.Visible == nil {
		tr.Visible = map[string]string{}
	}
	if tr.Candidates == nil {
		tr.Candidates = map[string]ExplainCandidate{}
	}
	if tr.Clipped == nil {
		tr.Clipped = map[string]bool{}
	}
	if tr.sections == nil {
		tr.sections = map[string]traceSection{}
	}
}

// Observe captures a single production run at a fixed time without rendering diagnostics.
func Observe(root string, opts Options, now time.Time) *Trace {
	tr := newTrace(now)
	opts.Explain = false
	pack, err := generate(root, opts, tr)
	if err == nil && tr.Pack == nil {
		tr.Pack = pack
	}
	if err != nil {
		tr.Err = err
	}
	return tr
}

func generate(repoRoot string, opts Options, tr *Trace) ([]byte, error) {
	now := time.Now()
	if tr != nil {
		ensureTrace(tr)
		now = tr.Now
	}
	task := strings.TrimSpace(opts.Task)
	if task == "" {
		return nil, errors.New("task is required")
	}
	if opts.Match != nil {
		if opts.Match.SectionGate != "" && opts.Experiment != nil {
			return nil, errors.New("section gate cannot combine with group experiments")
		}
		if opts.Match.BaselineGate && (opts.Experiment == nil || opts.Experiment.Mode != ExperimentB || opts.Experiment.MaxScoreThreshold != 28) {
			return nil, errors.New("baseline gate requires experiment B at 28")
		}
		if err := opts.Match.Validate(); err != nil {
			return nil, err
		}
	}

	modes := 0
	for _, enabled := range []bool{opts.Pointer, opts.Selective, opts.Brief, opts.Evidence != ""} {
		if enabled {
			modes++
		}
	}
	compact := modes > 0
	if compact {
		if opts.Explain || modes > 1 {
			return nil, errors.New("pointer, selective, brief, evidence and explain are mutually exclusive")
		}
		if tr == nil {
			tr = newTrace(now)
		}
	}
	var out bytes.Buffer
	fmt.Fprintln(&out, "# Knowblazer Recall Pack")
	fmt.Fprintln(&out)
	fmt.Fprintf(&out, "Task: %s\n", task)
	fmt.Fprintf(&out, "Generated at: %s\n", now.Format(time.RFC3339))
	fmt.Fprintln(&out)

	fmt.Fprintln(&out, "## Tier 1: Mandatory Constraints & Governance")
	fmt.Fprintln(&out, "> Directives in this tier represent mandatory project constraints and developer principles that must be strictly preserved.")
	fmt.Fprintln(&out)

	required := readExisting(tr,
		filepath.Join(repoRoot, "profile", "preferences.md"),
		filepath.Join(repoRoot, "profile", "decision-principles.md"),
	)
	writeSection(&out, "Developer Preferences", required)

	if opts.Project != "" {
		path, err := projectmap.ProjectFile(repoRoot, opts.Project)
		if err != nil {
			return nil, err
		}
		projectParts := readProjectContext(tr, path)
		writeSection(&out, "Project Context", projectParts)
		if compact {
			required = append(required, projectParts...)
		}
	}

	fmt.Fprintln(&out, "## Tier 2: Empirical Reference & Past Cases")
	fmt.Fprintln(&out, "> Heuristics in this tier provide historical troubleshooting patterns and empirical reference lessons to consult, not rigid commands.")
	fmt.Fprintln(&out)

	minScore := opts.MinScore
	if minScore <= 0 {
		minScore = DefaultMinScore
	}
	experience, diag := relevantExperience(repoRoot, task, opts.Project, opts.History, TopK, minScore, opts.Experiment, opts.Match, tr)
	if compact {
		if tr.Err != nil {
			return nil, errors.New("brief recall input unavailable")
		}
		return briefPack(opts, tr, required)
	}
	start := out.Len() + len("### Relevant Experience\n\n")
	writeSection(&out, "Relevant Experience", experience)

	daily := recentDaily(repoRoot, tr)
	writeSection(&out, "Recent Daily Notes", daily)

	fmt.Fprintln(&out, "## Cautions")
	fmt.Fprintln(&out)
	fmt.Fprintln(&out, "- This pack excludes inbox and quarantine by default.")
	fmt.Fprintln(&out, "- Tier 1 contains mandatory engineering constraints that must be preserved.")
	fmt.Fprintln(&out, "- Tier 2 provides historical lessons and reference heuristics to consult, not rigid commands.")
	fmt.Fprintln(&out, "- It prioritizes synthesized memory and uses fresh automatic memory as lower-confidence context.")
	fmt.Fprintln(&out, "- Verify commands and secrets before running anything.")

	if tr != nil {
		body := out.Bytes()
		tr.Pack = limitBytes(append([]byte(nil), body...), MaxPackBytes)
		end := len(body)
		if end > MaxPackBytes {
			tr.PackClipped = true
			end = MaxPackBytes - len("\n\n[truncated]")
		}
		for i, id := range tr.Display {
			part := strings.TrimSpace(experience[i])
			if part == "" {
				continue
			}
			n := min(len(part), max(0, end-start))
			if n > 0 {
				sec := tr.sections[id]
				lead := len(sec.content) - len(strings.TrimLeftFunc(sec.content, unicode.IsSpace))
				contentEnd := min(len(sec.content), MaxExperienceBytes)
				inPart := min(n, max(0, contentEnd-lead))
				bodyStart := max(0, len(sec.content)-len(sec.body)-lead)
				if inPart > bodyStart {
					if visible := strings.TrimSpace(part[bodyStart:inPart]); visible != "" {
						tr.Visible[id] = visible
					}
				}
			}
			tr.Clipped[id] = n < len(part) || len(tr.sections[id].content) > MaxExperienceBytes
			start += len(part) + 2
		}
	}

	if opts.Explain && diag != nil {
		fmt.Fprintln(&out)
		fmt.Fprintln(&out, "## Recall Diagnostics")
		fmt.Fprintln(&out)
		fmt.Fprintf(&out, "- Extracted Terms: %v\n", diag.Terms)
		fmt.Fprintf(&out, "- Minimum Score Threshold: %.2f\n", diag.MinScore)
		fmt.Fprintf(&out, "- Total Sections Evaluated: %d\n", diag.TotalScored)
		fmt.Fprintln(&out, "- Candidate Scoring:")
		if len(diag.Candidates) == 0 {
			fmt.Fprintln(&out, "  _No candidates found._")
		} else {
			for _, c := range diag.Candidates {
				status := "rejected"
				if c.Admitted {
					status = "admitted"
				}
				fmt.Fprintf(&out, "  - `%s` (BM25: %.2f, priority: %d, %s)\n", c.Breadcrumb, c.Score, c.Priority, status)
			}
		}
	}

	return limitBytes(out.Bytes(), MaxPackBytes), nil
}

func writeSection(out *bytes.Buffer, title string, parts []string) {
	fmt.Fprintf(out, "### %s\n\n", title)
	if len(parts) == 0 {
		fmt.Fprintln(out, "_No matching memory found._")
		fmt.Fprintln(out)
		return
	}
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		fmt.Fprintln(out, part)
		fmt.Fprintln(out)
	}
}

func readProjectContext(tr *Trace, path string) []string {
	content, err := os.ReadFile(path)
	if tr != nil && err != nil && !os.IsNotExist(err) {
		tr.Err = err
	}
	if err != nil || projectmap.IsTemplateProjectContent(string(content)) {
		return nil
	}
	return []string{limitString(string(content), 8*1024)}
}

func readExisting(tr *Trace, paths ...string) []string {
	var parts []string
	for _, path := range paths {
		content, err := os.ReadFile(path)
		if tr != nil && err != nil && !os.IsNotExist(err) {
			tr.Err = err
		}
		if err == nil {
			parts = append(parts, limitString(string(content), 8*1024))
		}
	}
	return parts
}

// displayLabel replaces a heading that carries no signal (a memory titled
// "Memory") with the first sentence of its body, so recalled context is
// readable without rewriting the stored memories.
func displayLabel(heading string, body string) string {
	if !textutil.IsGenericTitle(heading) {
		return heading
	}
	if summary := textutil.Summarize(body, 60); summary != "" {
		return summary
	}
	return heading
}

type sectionItem struct {
	ref        string
	path       string
	breadcrumb string
	priority   int
	content    string
	body       string
	title      string
	bmDoc      bm25.Document
}

func parseSections(relPath string, content string, priority int) []sectionItem {
	lines := strings.Split(content, "\n")
	docTitle := ""

	inFrontmatter := false
	var bodyLines []string

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if i == 0 && trimmed == "---" {
			inFrontmatter = true
			continue
		}
		if inFrontmatter {
			if trimmed == "---" {
				inFrontmatter = false
				continue
			}
			if strings.HasPrefix(trimmed, "title:") {
				docTitle = strings.Trim(strings.TrimPrefix(trimmed, "title:"), ` "'`)
			}
			continue
		}
		if docTitle == "" && strings.HasPrefix(trimmed, "# ") {
			docTitle = strings.TrimSpace(strings.TrimPrefix(trimmed, "# "))
		}
		bodyLines = append(bodyLines, line)
	}

	if docTitle == "" {
		docTitle = strings.TrimSuffix(filepath.Base(relPath), filepath.Ext(relPath))
	}

	type rawSection struct {
		heading string
		lines   []string
	}
	var rawSections []rawSection
	var currentHeading string
	var currentLines []string

	for _, line := range bodyLines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "## ") || strings.HasPrefix(trimmed, "### ") {
			if currentHeading != "" && len(currentLines) > 0 {
				rawSections = append(rawSections, rawSection{heading: currentHeading, lines: currentLines})
			}
			if strings.HasPrefix(trimmed, "## ") {
				currentHeading = strings.TrimSpace(strings.TrimPrefix(trimmed, "## "))
			} else {
				currentHeading = strings.TrimSpace(strings.TrimPrefix(trimmed, "### "))
			}
			currentLines = nil
			continue
		}
		if strings.HasPrefix(trimmed, "# ") && strings.TrimSpace(strings.TrimPrefix(trimmed, "# ")) == docTitle {
			continue
		}
		currentLines = append(currentLines, line)
	}
	if currentHeading != "" && len(currentLines) > 0 {
		rawSections = append(rawSections, rawSection{heading: currentHeading, lines: currentLines})
	}

	// If no subheadings found, treat entire document as a single section
	if len(rawSections) == 0 {
		breadcrumb := displayLabel(docTitle, content)
		freqs, length := textutil.TermFrequencies(relPath + "\n" + content)
		return []sectionItem{
			{
				path:       relPath,
				breadcrumb: breadcrumb,
				priority:   priority,
				content:    content, body: content,
				bmDoc: bm25.Document{
					Length: length,
					Freqs:  freqs,
				},
			},
		}
	}

	var out []sectionItem
	for _, sec := range rawSections {
		body := strings.TrimSpace(strings.Join(sec.lines, "\n"))
		if body == "" {
			continue
		}
		label := displayLabel(sec.heading, body)
		breadcrumb := docTitle + " > " + label
		if label == docTitle {
			breadcrumb = docTitle
		}
		rendered := fmt.Sprintf("#### %s\n\n%s", breadcrumb, body)
		freqs, length := textutil.TermFrequencies(relPath + "\n" + breadcrumb + "\n" + body)
		out = append(out, sectionItem{
			path:       relPath,
			breadcrumb: breadcrumb,
			priority:   priority,
			content:    rendered, body: body, title: breadcrumb,
			bmDoc: bm25.Document{
				Length: length,
				Freqs:  freqs,
			},
		})
	}
	return out
}

func relevantExperience(repoRoot string, task string, project string, history bool, maxFiles int, minScore float64, exp *ExperimentConfig, match *MatchConfig, tr *Trace) ([]string, *Diagnostics) {
	keywords := keywords(task)
	var md *MatchDiagnostics
	var mq matchQuery
	if match != nil {
		md = &MatchDiagnostics{}
		mq = prepareMatchQuery(match, task, md)
		if tr != nil {
			tr.Match = md
		}
	}
	if len(keywords) == 0 && (match == nil || len(mq.identifiers) == 0 && len(mq.compounds) == 0 && len(mq.concepts) == 0) {
		return nil, nil
	}

	diag := &Diagnostics{
		Terms:    keywords,
		MinScore: minScore,
	}

	var allSections []sectionItem
	var bmDocs []bm25.Document

	files := map[string]string{}
	var paths []string
	root := filepath.Join(repoRoot, "experience")
	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err == nil && entry.IsDir() && strings.EqualFold(entry.Name(), "quarantine") {
			return filepath.SkipDir
		}
		if err == nil && entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if tr != nil {
			if err != nil && !(path == root && os.IsNotExist(err)) {
				tr.Err = err
				return err
			}
		}
		if err != nil || entry.IsDir() || filepath.Ext(path) != ".md" || strings.EqualFold(entry.Name(), "README.md") {
			return nil
		}
		content, err := os.ReadFile(path)
		if tr != nil && err != nil {
			tr.Err = err
		}
		if err != nil {
			return nil
		}
		text := string(content)
		priority := experiencePriority(repoRoot, path)
		if priority == 2 && !isFreshAutoMemory(text) && !(history && govern.Historical(text)) {
			return nil
		}

		rel, err := filepath.Rel(repoRoot, path)
		if err != nil {
			rel = path
		}
		rel = filepath.ToSlash(rel)
		files[rel] = text
		paths = append(paths, rel)
		return nil
	})
	decisions := govern.Current(files, project, history)
	for _, rel := range paths {
		decision := decisions[rel]
		if decision.Hidden {
			continue
		}
		secs := parseSections(rel, files[rel], experiencePriority(repoRoot, filepath.Join(repoRoot, rel)))
		for i, sec := range secs {
			if decision.Warning != "" {
				sec.content = decision.Warning + "\n" + sec.content
			}
			if tr != nil {
				sec.ref = fmt.Sprintf("%s#s%d", sec.path, i+1)
				tr.Bodies[sec.ref] = sec.body
				tr.sections[sec.ref] = traceSection{content: sec.content, body: sec.body}
			}
			allSections = append(allSections, sec)
			bmDocs = append(bmDocs, sec.bmDoc)
		}
	}
	if len(bmDocs) == 0 {
		return nil, diag
	}

	diag.TotalScored = len(allSections)
	corpus := bm25.NewCorpus(bmDocs)
	var prepared []matchPrepared
	if match != nil {
		prepared = scoreMatchSections(match, mq, keywords, allSections, corpus, minScore, md)
	}
	type candidate struct {
		ref       string
		content   string
		body      string
		path      string
		score     float64
		baseScore float64
		priority  int
		freqs     map[string]int
	}
	var candidates []candidate
	var baseline []baselineEntry
	for i, sec := range allSections {
		var baseScore, score float64
		if match != nil {
			baseScore = prepared[i].baseScore
			score = prepared[i].finalScore
		} else {
			baseScore = corpus.Score(sec.bmDoc, keywords)
			score = baseScore
		}
		if match != nil && (match.BaselineGate || match.SectionGate == "guarded") && baseScore >= minScore {
			baseline = append(baseline, baselineEntry{path: sec.path, priority: sec.priority, score: baseScore})
		}
		admitted := score >= minScore
		diag.Candidates = append(diag.Candidates, ExplainCandidate{
			Path:       sec.path,
			Breadcrumb: sec.breadcrumb,
			Score:      score,
			Priority:   sec.priority,
			Admitted:   admitted,
		})
		if tr != nil {
			tr.Candidates[sec.ref] = diag.Candidates[len(diag.Candidates)-1]
		}
		if admitted {
			candidates = append(candidates, candidate{
				ref: sec.ref, content: sec.content, body: sec.body,
				path:      sec.path,
				score:     score,
				baseScore: baseScore,
				priority:  sec.priority,
				freqs:     sec.bmDoc.Freqs,
			})
		}
	}
	var order SourceOrder
	if match != nil {
		order = match.SourceOrder
	}
	sort.Slice(candidates, func(i, j int) bool {
		a, b := &candidates[i], &candidates[j]
		return order.before(a.priority, b.priority, a.score, b.score, a.path, b.path)
	})

	var selected []candidate
	for i, candidate := range candidates {
		if i >= maxFiles {
			break
		}
		selected = append(selected, candidate)
	}
	if match != nil && md != nil && len(selected) > 0 {
		md.SelectedBaseFirst = selected[0].baseScore
		md.SelectedFinalFirst = selected[0].score
		for _, c := range selected {
			if c.baseScore > md.SelectedBaseMax {
				md.SelectedBaseMax = c.baseScore
			}
			if c.score > md.SelectedFinalMax {
				md.SelectedFinalMax = c.score
			}
		}
	}
	if exp != nil && exp.Mode != "" {
		expSelected := make([]experimentCandidate, 0, len(selected))
		for _, c := range selected {
			expSelected = append(expSelected, experimentCandidate{path: c.path, body: c.body, score: c.score, freqs: c.freqs})
		}
		if match != nil && match.BaselineGate {
			expSelected = baselineGatePool(baseline, maxFiles)
		}
		diag := evaluateExperiment(exp, task, keywords, len(expSelected), expSelected, corpus.TotalDocs, corpus.DocFreq)
		if match != nil && match.BaselineGate && len(expSelected) == 0 {
			diag.Decision = "reject"
			diag.Reason = "baseline_empty"
		}
		// Use only the original query and selected bodies. A project label
		// scopes the request and cannot itself support or veto the answer.
		if match != nil && match.SupportGate && len(expSelected) > 0 && len(selected) > 0 {
			bodies := make([]string, len(selected))
			for i := range selected {
				bodies[i] = selected[i].body
			}
			applySupportGate(&diag, task, project, bodies)
		}
		if tr != nil {
			tr.Experiment = &diag
		}
		if diag.Decision == "reject" {
			selected = nil
		}
	}
	// Only filter after the gate. Never refill from ranks beyond the original top K.
	if !history && match != nil && match.SuppressSuperseded && len(selected) > 1 {
		lead := selected[0]
		kept := selected[:1]
		for _, other := range selected[1:] {
			if lead.path == other.path && supersededBy(task, lead.body, other.body) {
				md.Suppressed++
				continue
			}
			kept = append(kept, other)
		}
		selected = kept
	}
	if !history && match != nil && match.Corrections && len(selected) > 1 {
		// An explicit correction may rank below the original. If it has
		// multiple plausible targets, keep them all for review.
		removed := make([]bool, len(selected))
		for j, newer := range selected {
			target := -1
			for i, older := range selected {
				if i == j || older.path != newer.path || !corrects(task, newer.body, older.body) {
					continue
				}
				if target >= 0 {
					target = -1
					break
				}
				target = i
			}
			if target >= 0 {
				removed[target] = true
			}
		}
		kept := selected[:0]
		for i, c := range selected {
			if removed[i] {
				md.Corrected++
				continue
			}
			kept = append(kept, c)
		}
		selected = kept
	}
	// Filter survivors only. Applying corrections first prevents a stale
	// section from reappearing when its replacement lacks evidence.
	if match != nil && match.SectionGate != "" && len(selected) > 0 {
		guarded := false
		if match.SectionGate == "guarded" {
			for _, base := range baselineGatePool(baseline, maxFiles) {
				if base.score >= 28 {
					guarded = true
					break
				}
			}
		}
		kept := selected[:0]
		for _, c := range selected {
			strong, veto := sectionEvidence(task, project, c.body)
			fallback := guarded || match.SectionGate == "hybrid" && c.baseScore >= 28
			if veto {
				md.SectionVetoed++
			}
			if !veto && (strong || fallback) {
				kept = append(kept, c)
			}
		}
		md.SectionRemoved = len(selected) - len(kept)
		selected = kept
	}
	var parts []string
	for _, candidate := range selected {
		if tr != nil {
			tr.Ranked = append(tr.Ranked, candidate.ref)
		}
		parts = append(parts, limitString(candidate.content, MaxExperienceBytes))
	}
	if tr != nil {
		tr.Display = LongContextReorder(tr.Ranked)
	}
	return LongContextReorder(parts), diag
}

// LongContextReorder reorders items according to the U-shaped attention distribution:
// the most relevant items are placed at the beginning and end, while less relevant
// items are placed in the middle.
func LongContextReorder(items []string) []string {
	if len(items) <= 2 {
		out := make([]string, len(items))
		copy(out, items)
		return out
	}

	var left []string
	var right []string

	for i, item := range items {
		if i%2 == 0 {
			left = append(left, item)
		} else {
			right = append(right, item)
		}
	}

	for i, j := 0, len(right)-1; i < j; i, j = i+1, j-1 {
		right[i], right[j] = right[j], right[i]
	}

	return append(left, right...)
}

func experiencePriority(repoRoot string, path string) int {
	rel, err := filepath.Rel(filepath.Join(repoRoot, "experience"), path)
	if err != nil {
		return 1
	}
	rel = filepath.ToSlash(rel)
	if strings.HasPrefix(rel, "synthesized/") {
		return 0
	}
	if strings.HasPrefix(rel, "auto/") {
		return 2
	}
	return 1
}

func isFreshAutoMemory(content string) bool {
	return govern.Fresh(content)
}

func recentDaily(repoRoot string, tr *Trace) []string {
	now := time.Now()
	if tr != nil {
		now = tr.Now
	}
	paths := []string{
		filepath.Join(repoRoot, "daily", now.Format("2006-01-02")+".md"),
		filepath.Join(repoRoot, "daily", now.AddDate(0, 0, -1).Format("2006-01-02")+".md"),
	}
	return readExisting(tr, paths...)
}

func keywords(task string) []string {
	return textutil.Tokenize(task)
}

func limitString(value string, max int) string {
	if len(value) <= max {
		return value
	}
	return value[:max] + "\n\n[truncated]"
}

func limitBytes(value []byte, max int) []byte {
	if len(value) <= max {
		return value
	}
	truncated := []byte("\n\n[truncated]")
	if max <= len(truncated) {
		return value[:max]
	}
	out := make([]byte, max)
	copy(out, value[:max-len(truncated)])
	copy(out[max-len(truncated):], truncated)
	return out
}

// Sections returns annotation bodies without generated breadcrumbs.
func Sections(root, path, text string) map[string]string {
	p := experiencePriority(root, filepath.Join(root, path))
	out := map[string]string{}
	if p != 2 || isFreshAutoMemory(text) {
		for i, s := range parseSections(path, text, p) {
			out[fmt.Sprintf("%s#s%d", path, i+1)] = s.body
		}
	}
	return out
}
