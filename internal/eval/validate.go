package eval

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
)

func isNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func objectField(m map[string]json.RawMessage, name string) (map[string]json.RawMessage, error) {
	raw, ok := m[name]
	if !ok {
		return nil, fmt.Errorf("missing %s", name)
	}
	if isNull(raw) {
		return nil, fmt.Errorf("null %s", name)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		return nil, fmt.Errorf("invalid %s", name)
	}
	return obj, nil
}

func scalarField(m map[string]json.RawMessage, name string) (json.RawMessage, error) {
	raw, ok := m[name]
	if !ok {
		return nil, fmt.Errorf("missing %s", name)
	}
	if isNull(raw) {
		return nil, fmt.Errorf("null %s", name)
	}
	return raw, nil
}

func stringField(m map[string]json.RawMessage, name string) (string, error) {
	raw, err := scalarField(m, name)
	if err != nil {
		return "", err
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil || s == "" {
		return "", fmt.Errorf("invalid %s", name)
	}
	return s, nil
}

func boolField(m map[string]json.RawMessage, name string) (bool, error) {
	raw, err := scalarField(m, name)
	if err != nil {
		return false, err
	}
	var v bool
	if err := json.Unmarshal(raw, &v); err != nil {
		return false, fmt.Errorf("invalid %s", name)
	}
	return v, nil
}

func intField(m map[string]json.RawMessage, name string) (int, error) {
	raw, err := scalarField(m, name)
	if err != nil {
		return 0, err
	}
	var v int
	if err := json.Unmarshal(raw, &v); err != nil {
		return 0, fmt.Errorf("invalid %s", name)
	}
	return v, nil
}

func floatField(m map[string]json.RawMessage, name string) (float64, error) {
	raw, err := scalarField(m, name)
	if err != nil {
		return 0, err
	}
	var v float64
	if err := json.Unmarshal(raw, &v); err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, fmt.Errorf("invalid %s", name)
	}
	return v, nil
}

func listField(m map[string]json.RawMessage, name string) ([]string, error) {
	raw, ok := m[name]
	if !ok {
		return nil, fmt.Errorf("missing %s", name)
	}
	if isNull(raw) {
		return nil, nil
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(raw, &arr); err != nil {
		return nil, fmt.Errorf("invalid %s", name)
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		if isNull(item) {
			return nil, fmt.Errorf("null entry in %s", name)
		}
		var s string
		if err := json.Unmarshal(item, &s); err != nil || s == "" {
			return nil, fmt.Errorf("invalid entry in %s", name)
		}
		out = append(out, s)
	}
	return out, nil
}

func hasString(list []string, value string) bool {
	for _, item := range list {
		if item == value {
			return true
		}
	}
	return false
}

func uniqueStrings(list []string) bool {
	seen := map[string]bool{}
	for _, item := range list {
		if seen[item] {
			return false
		}
		seen[item] = true
	}
	return true
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]int{}
	for _, item := range a {
		seen[item]++
	}
	for _, item := range b {
		if seen[item] == 0 {
			return false
		}
		seen[item]--
	}
	return true
}

func almostEqual(a, b float64) bool {
	return math.Abs(a-b) <= 1e-12
}

func parseBaseline(b []byte, cur *Report) (*Report, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil || raw == nil {
		return nil, fmt.Errorf("not a report object")
	}
	for _, name := range []string{"Schema", "Scoring", "Snapshot", "Cases", "AsOf", "Split", "Redaction", "Algorithm", "Evaluator", "Platform"} {
		if _, err := stringField(raw, name); err != nil {
			return nil, err
		}
	}
	for _, name := range []string{"MinScore", "TopK", "SectionBytes", "PackBytes", "Files", "Sections", "Samples"} {
		if name == "MinScore" {
			if _, err := floatField(raw, name); err != nil {
				return nil, err
			}
			continue
		}
		v, err := intField(raw, name)
		if err != nil || v < 0 {
			return nil, fmt.Errorf("invalid %s", name)
		}
	}
	if tok, ok := raw["Tokens"]; !ok {
		return nil, fmt.Errorf("missing Tokens")
	} else if !isNull(tok) {
		var n int
		if err := json.Unmarshal(tok, &n); err != nil || n < 0 {
			return nil, fmt.Errorf("invalid Tokens")
		}
	}
	lat, err := objectField(raw, "LatencyNS")
	if err != nil {
		return nil, err
	}
	for _, name := range []string{"N", "P50", "P95"} {
		v, err := intField(lat, name)
		if err != nil || v < 0 {
			return nil, fmt.Errorf("invalid LatencyNS.%s", name)
		}
	}
	gr, err := objectField(raw, "Groups")
	if err != nil {
		return nil, err
	}
	for name := range gr {
		gm, err := objectField(gr, name)
		if err != nil {
			return nil, err
		}
		for _, key := range []string{"Count", "Rates", "Costs", "Failures"} {
			if _, ok := gm[key]; !ok {
				return nil, fmt.Errorf("missing Groups.%s.%s", name, key)
			}
		}
		if c, err := intField(gm, "Count"); err != nil || c < 0 {
			return nil, fmt.Errorf("invalid Groups.%s.Count", name)
		}
		for _, key := range []string{"Rates", "Costs", "Failures"} {
			if _, err := objectField(gm, key); err != nil {
				return nil, fmt.Errorf("invalid Groups.%s.%s", name, key)
			}
		}
	}
	if _, ok := gr["overall"]; !ok {
		return nil, fmt.Errorf("missing Groups.overall")
	}
	if raw["Changes"] == nil {
		return nil, fmt.Errorf("missing Changes")
	}
	if raw["Directions"] == nil {
		return nil, fmt.Errorf("missing Directions")
	}
	rowsRaw, ok := raw["Rows"]
	if !ok {
		return nil, fmt.Errorf("missing Rows")
	}
	if isNull(rowsRaw) {
		return nil, fmt.Errorf("null Rows")
	}
	var rawRows []json.RawMessage
	if err := json.Unmarshal(rowsRaw, &rawRows); err != nil || rawRows == nil {
		return nil, fmt.Errorf("invalid Rows")
	}
	if len(rawRows) != len(cur.Rows) {
		return nil, fmt.Errorf("row count mismatch")
	}
	rowFields := []string{"ID", "Split", "Scenario", "Rank", "Answered", "Rejected", "ForbiddenRetrieved", "Exposed", "Retained", "PackClipped", "Ranked", "Display", "Visible", "Clipped", "Candidates", "Costs", "Metrics"}
	for i, rr := range rawRows {
		if isNull(rr) {
			return nil, fmt.Errorf("null Rows[%d]", i)
		}
		var rm map[string]json.RawMessage
		if err := json.Unmarshal(rr, &rm); err != nil || rm == nil {
			return nil, fmt.Errorf("invalid Rows[%d]", i)
		}
		for _, name := range rowFields {
			if _, ok := rm[name]; !ok {
				return nil, fmt.Errorf("missing Rows[%d].%s", i, name)
			}
		}
		if _, err := stringField(rm, "ID"); err != nil {
			return nil, fmt.Errorf("Rows[%d]: %w", i, err)
		}
		split, err := stringField(rm, "Split")
		if err != nil || split != "dev" && split != "holdout" {
			return nil, fmt.Errorf("Rows[%d]: invalid Split", i)
		}
		if _, err := stringField(rm, "Scenario"); err != nil {
			return nil, fmt.Errorf("Rows[%d]: %w", i, err)
		}
		rank, err := intField(rm, "Rank")
		if err != nil || rank < 0 || rank > cur.TopK {
			return nil, fmt.Errorf("Rows[%d]: invalid Rank", i)
		}
		for _, name := range []string{"Answered", "Rejected", "ForbiddenRetrieved", "Exposed", "Retained", "PackClipped"} {
			if _, err := boolField(rm, name); err != nil {
				return nil, fmt.Errorf("Rows[%d]: %w", i, err)
			}
		}
		ranked, err := listField(rm, "Ranked")
		if err != nil {
			return nil, fmt.Errorf("Rows[%d]: %w", i, err)
		}
		if len(ranked) > cur.TopK || !uniqueStrings(ranked) {
			return nil, fmt.Errorf("Rows[%d]: invalid Ranked", i)
		}
		display, err := listField(rm, "Display")
		if err != nil || len(display) != len(ranked) || !uniqueStrings(display) || !sameStrings(ranked, display) {
			return nil, fmt.Errorf("Rows[%d]: invalid Display", i)
		}
		visible, err := listField(rm, "Visible")
		if err != nil {
			return nil, fmt.Errorf("Rows[%d]: %w", i, err)
		}
		clipped, err := listField(rm, "Clipped")
		if err != nil {
			return nil, fmt.Errorf("Rows[%d]: %w", i, err)
		}
		lastPos := -1
		for _, id := range visible {
			pos := -1
			for j, shown := range display {
				if shown == id {
					pos = j
					break
				}
			}
			if pos <= lastPos {
				return nil, fmt.Errorf("Rows[%d]: invalid Visible", i)
			}
			lastPos = pos
		}
		for _, id := range clipped {
			if !hasString(display, id) || !uniqueStrings(clipped) {
				return nil, fmt.Errorf("Rows[%d]: invalid Clipped", i)
			}
		}
		cands, err := objectField(rm, "Candidates")
		if err != nil {
			return nil, fmt.Errorf("Rows[%d]: %w", i, err)
		}
		for id, cr := range cands {
			if id == "" || isNull(cr) {
				return nil, fmt.Errorf("Rows[%d]: invalid Candidate", i)
			}
			var cm map[string]json.RawMessage
			if err := json.Unmarshal(cr, &cm); err != nil || cm == nil {
				return nil, fmt.Errorf("Rows[%d]: invalid Candidate", i)
			}
			score, err := floatField(cm, "Score")
			if err != nil || score < 0 {
				return nil, fmt.Errorf("Rows[%d]: invalid Candidate Score", i)
			}
			priority, err := intField(cm, "Priority")
			if err != nil || priority < 0 {
				return nil, fmt.Errorf("Rows[%d]: invalid Candidate Priority", i)
			}
			admitted, err := boolField(cm, "Admitted")
			if err != nil || admitted != (score >= cur.MinScore) {
				return nil, fmt.Errorf("Rows[%d]: invalid Candidate Admitted", i)
			}
		}
		costs, err := objectField(rm, "Costs")
		if err != nil {
			return nil, fmt.Errorf("Rows[%d]: %w", i, err)
		}
		costValues := map[string]int{}
		for _, name := range []string{"PackBytes", "PackRunes", "ExperienceBytes", "ExperienceRunes"} {
			v, err := intField(costs, name)
			if err != nil || v < 0 {
				return nil, fmt.Errorf("Rows[%d]: invalid Costs.%s", i, name)
			}
			costValues[name] = v
		}
		if costValues["ExperienceBytes"] > costValues["PackBytes"] || costValues["ExperienceRunes"] > costValues["PackRunes"] ||
			costValues["ExperienceRunes"] > costValues["ExperienceBytes"] || costValues["PackRunes"] > costValues["PackBytes"] ||
			costValues["PackBytes"] > cur.PackBytes {
			return nil, fmt.Errorf("Rows[%d]: inconsistent Costs", i)
		}
		metricsRaw, err := objectField(rm, "Metrics")
		if err != nil {
			return nil, fmt.Errorf("Rows[%d]: %w", i, err)
		}
		for name := range metricsRaw {
			v, err := floatField(metricsRaw, name)
			if err != nil || v < 0 || v > 1 {
				return nil, fmt.Errorf("Rows[%d]: invalid Metrics.%s", i, name)
			}
		}
	}

	var old Report
	if err := json.Unmarshal(b, &old); err != nil {
		return nil, fmt.Errorf("invalid report shape")
	}
	if old.Conditions != cur.Conditions {
		return nil, fmt.Errorf("conditions mismatch")
	}
	if old.MinScore != cur.MinScore || old.TopK != cur.TopK || old.SectionBytes != cur.SectionBytes ||
		old.PackBytes != cur.PackBytes || old.Files != cur.Files || old.Sections != cur.Sections {
		return nil, fmt.Errorf("parameters mismatch")
	}
	if old.Samples != cur.Samples || old.Samples != len(old.Rows) {
		return nil, fmt.Errorf("sample count mismatch")
	}
	if old.Algorithm == "" || old.Evaluator == "" || old.Platform == "" {
		return nil, fmt.Errorf("missing versions")
	}
	for i := range old.Rows {
		other, row := old.Rows[i], cur.Rows[i]
		if err := validateRow(other); err != nil {
			return nil, fmt.Errorf("Rows[%d]: %w", i, err)
		}
		if other.ID != row.ID || other.Split != row.Split || other.Scenario != row.Scenario || other.Answered != row.Answered {
			return nil, fmt.Errorf("Rows[%d]: case mismatch", i)
		}
	}
	return &old, nil
}

func validateRow(r Row) error {
	if len(r.Ranked) != len(r.Display) || !uniqueStrings(r.Ranked) || !uniqueStrings(r.Display) || !sameStrings(r.Ranked, r.Display) {
		return fmt.Errorf("invalid ranked/display")
	}
	if r.Rejected != (len(r.Ranked) == 0) {
		return fmt.Errorf("inconsistent Rejected")
	}
	if !r.Answered && r.Rank != 0 {
		return fmt.Errorf("unanswered row has rank")
	}
	if r.Rank > 0 && r.Rank > len(r.Ranked) {
		return fmt.Errorf("rank outside Ranked")
	}
	if r.Rank == 0 && r.Retained {
		return fmt.Errorf("retained without rank")
	}
	if r.Exposed && (!r.ForbiddenRetrieved || len(r.Visible) == 0) {
		return fmt.Errorf("inconsistent Exposed")
	}
	if r.ForbiddenRetrieved && len(r.Ranked) == 0 {
		return fmt.Errorf("forbidden source not ranked")
	}
	if len(r.Visible) == 0 && r.Costs["ExperienceBytes"] != 0 || len(r.Visible) == 0 && r.Costs["ExperienceRunes"] != 0 {
		return fmt.Errorf("visible cost mismatch")
	}
	if len(r.Visible) > 0 && (r.Costs["ExperienceBytes"] == 0 || r.Costs["ExperienceRunes"] == 0) {
		return fmt.Errorf("visible cost mismatch")
	}
	expected := map[string]float64{}
	if r.Answered {
		expected["Hit@1"] = bit(r.Rank == 1)
		expected["Hit@3"] = bit(r.Rank > 0 && r.Rank <= 3)
		expected["MRR@5"] = 0
		if r.Rank > 0 {
			expected["MRR@5"] = 1 / float64(r.Rank)
			expected["Retention"] = bit(r.Retained)
		}
	} else {
		expected["Reject"] = bit(r.Rejected)
	}
	_, expKey := r.Metrics["Exposure"]
	_, forbKey := r.Metrics["ForbiddenRetrieved"]
	if expKey != forbKey {
		return fmt.Errorf("partial exposure metrics")
	}
	if expKey {
		expected["Exposure"] = bit(r.Exposed)
		expected["ForbiddenRetrieved"] = bit(r.ForbiddenRetrieved)
	}
	if len(r.Metrics) != len(expected) {
		return fmt.Errorf("metric set mismatch")
	}
	for name, want := range expected {
		got, ok := r.Metrics[name]
		if !ok || !almostEqual(got, want) {
			return fmt.Errorf("metric mismatch: %s", name)
		}
	}
	return nil
}

// Keep the helper reachable for callers that used the old boolean compare shape.
func compareReport(r *Report, b []byte) error {
	old, err := parseBaseline(b, r)
	if err != nil {
		return err
	}
	r.Directions = map[string][]string{"improved": {}, "regressed": {}, "same": {}}
	r.Changes = nil
	for i, n := range r.Rows {
		o := old.Rows[i]
		_, forbidden := o.Metrics["Exposure"]
		a := metrics(o, forbidden)
		z := n.Metrics
		key := "MRR@5"
		if !n.Answered {
			key = "Reject"
		}
		d := "same"
		if a[key] < z[key] {
			d = "improved"
		} else if a[key] > z[key] {
			d = "regressed"
		}
		r.Directions[d] = append(r.Directions[d], n.ID)
		r.Changes = append(r.Changes, Change{n.ID, d, o.Rank, n.Rank, a, z})
	}
	return nil
}
