package recall

import "sort"

type baselineEntry struct {
	path     string
	priority int
	score    float64
}

// rankBefore is shared by both pools so admission order cannot drift.
func rankBefore(ap, bp int, as, bs float64, ax, bx string) bool {
	if ap != bp {
		return ap < bp
	}
	if as != bs {
		return as > bs
	}
	return ax < bx
}

func baselineGatePool(pool []baselineEntry, limit int) []experimentCandidate {
	if limit <= 0 {
		return nil
	}
	entries := make([]baselineEntry, len(pool))
	copy(entries, pool)
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		return rankBefore(a.priority, b.priority, a.score, b.score, a.path, b.path)
	})
	n := limit
	if n > len(entries) {
		n = len(entries)
	}
	out := make([]experimentCandidate, n)
	for i := 0; i < n; i++ {
		out[i] = experimentCandidate{path: entries[i].path, score: entries[i].score}
	}
	return out
}
