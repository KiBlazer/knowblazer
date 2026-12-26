package recall

// SourceOrder changes experimental ranking only. The zero value preserves priority tiers.
type SourceOrder string

func (o SourceOrder) Valid() bool {
	switch o {
	case "", "score", "soft80", "soft50":
		return true
	}
	return false
}

func (o SourceOrder) weight(p int) float64 {
	if p != 1 {
		return 1
	}
	switch o {
	case "soft80":
		return 0.8
	case "soft50":
		return 0.5
	}
	return 1
}

func (o SourceOrder) before(ap, bp int, as, bs float64, ax, bx string) bool {
	if o == "" || ap == bp || ap >= 2 || bp >= 2 {
		return rankBefore(ap, bp, as, bs, ax, bx)
	}
	// Only compare the two non-automatic tiers on the adjusted scale.
	wa, wb := as*o.weight(ap), bs*o.weight(bp)
	if wa != wb {
		return wa > wb
	}
	return ap < bp
}
