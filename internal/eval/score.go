package eval

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/knowblazer/knowblazer/internal/recall"
)

type Answer struct{ Ref, Evidence string }
type Case struct {
	ID, Topic, Split, Scenario, Project, Query, Reason string
	Accept                                             []Answer
	Forbid, Tags                                       []string
}

func norm(s string) string { return strings.Join(strings.Fields(s), " ") }

var safe = regexp.MustCompile(`^[\pL\pN_][-\pL\pN_.]*$`)

func labels(data []byte, bodies map[string]string) ([]Case, bool) {
	var out []Case
	ids := map[string]bool{}
	topics := map[string]string{}
	if !utf8.Valid(data) {
		return nil, false
	}
	for _, line := range bytes.Split(bytes.TrimSuffix(data, []byte("\n")), []byte("\n")) {
		var c Case
		var fields map[string]json.RawMessage
		if json.Unmarshal(line, &c) != nil || json.Unmarshal(line, &fields) != nil ||
			len(fields["project"]) == 0 || string(fields["project"]) == "null" ||
			!safe.MatchString(c.ID) || ids[c.ID] || norm(c.Topic) == "" || norm(c.Query) == "" || norm(c.Reason) == "" ||
			c.Accept == nil || c.Forbid == nil ||
			c.Project != "" && (!safe.MatchString(c.Project) || strings.EqualFold(c.Project, "quarantine")) {
			return nil, false
		}
		if c.Split != "dev" && c.Split != "holdout" || topics[c.Topic] != "" && topics[c.Topic] != c.Split {
			return nil, false
		}
		ids[c.ID] = true
		topics[c.Topic] = c.Split
		switch c.Scenario {
		case "cross_project", "conflict", "historical_conflict":
			if len(c.Forbid) == 0 {
				return nil, false
			}
		case "identifier", "technical_identifier", "chinese_task", "project", "project_specific", "no_answer":
		default:
			return nil, false
		}
		if (c.Scenario == "no_answer") != (len(c.Accept) == 0) {
			return nil, false
		}
		if bodies == nil {
			out = append(out, c)
			continue
		}
		for _, a := range c.Accept {
			if norm(a.Evidence) == "" || !strings.Contains(norm(bodies[a.Ref]), norm(a.Evidence)) || slices.Contains(c.Forbid, a.Ref) {
				return nil, false
			}
		}
		for _, f := range c.Forbid {
			if _, ok := bodies[f]; !ok {
				return nil, false
			}
		}
		out = append(out, c)
	}
	return out, true
}

type Candidate struct {
	Score    float64
	Priority int
	Admitted bool
}
type Row struct {
	ID, Split, Scenario                                                    string
	Rank                                                                   int
	Answered, Rejected, ForbiddenRetrieved, Exposed, Retained, PackClipped bool
	Ranked, Display, Visible, Clipped                                      []string
	Candidates                                                             map[string]Candidate
	Costs                                                                  map[string]int
	Metrics                                                                map[string]float64
}

func bit(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func score(c Case, tr *recall.Trace, ids map[string]string, bodies map[string]string) Row {
	r := Row{ID: c.ID, Split: c.Split, Scenario: c.Scenario, Answered: len(c.Accept) > 0, Rejected: len(tr.Ranked) == 0, PackClipped: tr.PackClipped,
		Candidates: map[string]Candidate{}, Costs: map[string]int{"PackBytes": len(tr.Pack), "PackRunes": utf8.RuneCount(tr.Pack), "ExperienceBytes": 0, "ExperienceRunes": 0}}
	for ref, v := range tr.Candidates {
		r.Candidates[ids[ref]] = Candidate{v.Score, v.Priority, v.Admitted}
	}
	for i, ref := range tr.Ranked {
		r.Ranked = append(r.Ranked, ids[ref])
		if slices.Contains(c.Forbid, ref) {
			r.ForbiddenRetrieved = true
		}
		for _, a := range c.Accept {
			if a.Ref == ref && r.Rank == 0 {
				r.Rank = i + 1
			}
		}
	}
	for _, ref := range tr.Display {
		id := ids[ref]
		r.Display = append(r.Display, id)
		if tr.Clipped[ref] {
			r.Clipped = append(r.Clipped, id)
		}
		body := tr.Visible[ref]
		if body == "" {
			continue
		}
		r.Visible = append(r.Visible, id)
		r.Costs["ExperienceBytes"] += len(body)
		r.Costs["ExperienceRunes"] += utf8.RuneCountInString(body)
		if slices.Contains(c.Forbid, ref) {
			r.Exposed = true
		}
		for _, a := range c.Accept {
			if a.Ref == ref && strings.Contains(norm(body), norm(a.Evidence)) {
				r.Retained = true
			}
		}
	}
	r.Metrics = metrics(r, len(c.Forbid) > 0)
	return r
}

func metrics(r Row, forbidden bool) map[string]float64 {
	m := map[string]float64{}
	if r.Answered {
		m["Hit@1"] = bit(r.Rank == 1)
		m["Hit@3"] = bit(r.Rank > 0 && r.Rank <= 3)
		m["MRR@5"] = 0
		if r.Rank > 0 {
			m["MRR@5"] = 1 / float64(r.Rank)
			m["Retention"] = bit(r.Retained)
		}
	} else {
		m["Reject"] = bit(r.Rejected)
	}
	if forbidden {
		m["Exposure"] = bit(r.Exposed)
		m["ForbiddenRetrieved"] = bit(r.ForbiddenRetrieved)
	}
	return m
}

type Rate struct {
	Sum   float64
	N     int
	Value *float64
}

var metricNames = [...]string{"Hit@1", "Hit@3", "MRR@5", "Reject", "Exposure", "ForbiddenRetrieved", "Retention"}

func summary(rows []Row) map[string]Rate {
	out := map[string]Rate{}
	for _, k := range metricNames {
		var a Rate
		for _, r := range rows {
			m := r.Metrics
			if m == nil {
				m = metrics(r, false)
			}
			if v, ok := m[k]; ok {
				a.N++
				a.Sum += v
			}
		}
		if a.N > 0 {
			v := a.Sum / float64(a.N)
			a.Value = &v
		}
		out[k] = a
	}
	return out
}
