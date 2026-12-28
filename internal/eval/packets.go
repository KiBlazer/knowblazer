package eval

import "github.com/knowblazer/knowblazer/internal/recall"

type packetSource struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}
type factPacket struct {
	Query   string         `json:"query"`
	Project string         `json:"project"`
	Sources []packetSource `json:"sources"`
}

// Export only the text delivered to the consumer, in presentation order.
// No rankings, filenames, expected answers, scenarios or annotation IDs.
func makePacket(c Case, tr *recall.Trace, ids map[string]string) factPacket {
	p := factPacket{Query: c.Query, Project: c.Project, Sources: []packetSource{}}
	for _, ref := range tr.Display {
		if text := tr.Visible[ref]; text != "" {
			p.Sources = append(p.Sources, packetSource{ids[ref], text})
		}
	}
	return p
}
