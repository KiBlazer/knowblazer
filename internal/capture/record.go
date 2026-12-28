package capture

import (
	"errors"
	"strings"
	"unicode"

	"github.com/knowblazer/knowblazer/internal/textutil"
)

// Record describes a structured memory record. When all fields are empty,
// Markdown falls back to the legacy memory format.
type Record struct {
	Kind      string
	When      string
	Verify    string
	Reference string
}

var kindLabels = map[string]string{
	"lesson":       "Lesson",
	"decision":     "Decision",
	"failure":      "Failure",
	"verification": "Verification",
}

func validField(value string) bool {
	if strings.TrimSpace(value) == "" {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return false
		}
	}
	return true
}

// Markdown renders r as Markdown with the provided text. Invalid input is
// rejected with an error that never includes the offending value.
func (r Record) Markdown(text string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", errors.New("capture: text must not be blank")
	}

	// Legacy format: no structured fields are set.
	if r.Kind == "" && r.When == "" && r.Verify == "" && r.Reference == "" {
		return "# Memory\n\n" + text + "\n", nil
	}

	label, ok := kindLabels[r.Kind]
	if !ok {
		return "", errors.New("capture: invalid kind")
	}
	if !validField(text) {
		return "", errors.New("capture: invalid text")
	}
	if r.When == "" {
		return "", errors.New("capture: missing when")
	}
	if !validField(r.When) {
		return "", errors.New("capture: invalid when")
	}
	if r.Kind == "verification" && r.Verify == "" {
		return "", errors.New("capture: missing verify")
	}
	if r.Verify != "" && !validField(r.Verify) {
		return "", errors.New("capture: invalid verify")
	}
	if r.Reference != "" && !validField(r.Reference) {
		return "", errors.New("capture: invalid reference")
	}

	var b strings.Builder
	b.WriteString("---\nmemory_kind: ")
	b.WriteString(r.Kind)
	b.WriteString("\n---\n# ")
	b.WriteString(label + " — " + textutil.Summarize(text, 44))
	b.WriteString("\n\n")
	b.WriteString("When: ")
	b.WriteString(r.When)
	b.WriteByte('\n')
	b.WriteString(label)
	b.WriteString(": ")
	b.WriteString(text)
	b.WriteByte('\n')
	if r.Verify != "" {
		b.WriteString("Verify: ")
		b.WriteString(r.Verify)
		b.WriteByte('\n')
	}
	if r.Reference != "" {
		b.WriteString("Reference: ")
		b.WriteString(r.Reference)
		b.WriteByte('\n')
	}
	return b.String(), nil
}
