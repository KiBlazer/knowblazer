package recall

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/knowblazer/knowblazer/internal/textutil"
)

// evidenceID is a content identifier, not a path or an authorization token.
// Resolution always uses the current task's permitted ranked candidates.
func evidenceID(opts Options, ref, content string) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%t\x00%d:%s%d:%s%d:%s%s", opts.History, len(opts.Project), opts.Project, len(opts.Task), opts.Task, len(ref), ref, content)))
	return fmt.Sprintf("%x", sum[:10])
}

func clipExcerpt(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "… [excerpt]"
}

// Preview coverage affects display only. All ranked references remain available.
func preview(task, content string) bool {
	terms := textutil.TokenSet(task)
	found := textutil.TokenSet(content)
	hits := 0
	for t := range terms {
		if _, ok := found[t]; ok {
			hits++
		}
	}
	return hits > 0 && 2*hits >= len(terms)
}

func briefPack(opts Options, tr *Trace, required []string) ([]byte, error) {
	var out bytes.Buffer
	for _, s := range required {
		if strings.TrimSpace(s) != "" {
			fmt.Fprintf(&out, "## Required context\n%s\n", strings.TrimSpace(s))
		}
	}
	if out.Len() > MaxPackBytes-1024 {
		return nil, errors.New("required context exceeds brief budget")
	}
	if opts.Pointer || opts.Selective {
		if ref := selectEvidence(opts.Task, tr); ref != "" {
			sec := tr.sections[ref]
			if opts.Pointer {
				fmt.Fprintf(&out, "## Unverified reference. Expand before use and check lifecycle warnings.\n[%s]\n", evidenceID(opts, ref, sec.content))
				if label := referenceLabel(sec.body); label != "" {
					fmt.Fprintf(&out, "Reference: %s\n", label)
				}
			} else if out.Len()+len(sec.content)+512 <= MaxPackBytes {
				fmt.Fprintf(&out, "## Reference only. Verify scope and current code before use.\n[%s] %s\n%s\n", evidenceID(opts, ref, sec.content), clipExcerpt(ref, 180), sec.content)
			}
		}
		tr.Pack = out.Bytes()
		return tr.Pack, nil
	}
	out.WriteString("## Reference only. Verify scope and current code before use.\n")
	matched := false
	for i, ref := range tr.Ranked {
		sec := tr.sections[ref]
		id := evidenceID(opts, ref, sec.content)
		if opts.Evidence != "" && id != opts.Evidence {
			continue
		}
		matched = true
		fmt.Fprintf(&out, "[%s] %s\n", id, clipExcerpt(ref, 180))
		if opts.Evidence != "" {
			out.WriteString(clipExcerpt(sec.content, MaxPackBytes-out.Len()-32))
			out.WriteByte('\n')
			break
		}
		if i == 0 && preview(opts.Task, sec.body) {
			out.WriteString(clipExcerpt(strings.TrimSpace(sec.content), 640))
			out.WriteByte('\n')
		}
	}
	if !matched {
		if opts.Evidence != "" {
			return nil, errors.New("unknown or stale evidence for current request")
		}
		out.WriteString("No matching experience.\n")
	}
	if out.Len() > MaxPackBytes {
		return nil, errors.New("evidence exceeds available budget")
	}
	tr.Pack = out.Bytes()
	return tr.Pack, nil
}
