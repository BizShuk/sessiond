package sanitize

import (
	"regexp"
	"slices"
	"strings"

	"github.com/bizshuk/securitysdk/svc/redact"
)

// Result is a redaction together with the texts it started from.
type Result struct {
	redact.Result
	before []string
}

// Value is a secret that was found, in plain text. Never log it.
type Value struct {
	Placeholder, Text string
}

// Values recovers the distinct secrets by comparing the texts before and after, because a
// redact.Finding does not hold them. Secrets with nothing between them come out as one value.
func (r Result) Values() []Value {
	if len(r.Findings) == 0 {
		return nil
	}
	names := make([]string, len(r.Findings))
	for i, f := range r.Findings {
		names[i] = regexp.QuoteMeta(f.Placeholder)
	}
	placeholders := regexp.MustCompile("(?:" + strings.Join(names, "|") + ")+")
	var out []Value
	for i, after := range r.Texts {
		before := r.before[i]
		if before == after {
			continue
		}
		marks := placeholders.FindAllStringIndex(after, -1)
		pos := 0 // in before
		for j, m := range marks {
			if j == 0 {
				pos = m[0]
			}
			// The value ends where the text up to the next placeholder starts.
			end := len(before) - (len(after) - m[1])
			next := ""
			if j+1 < len(marks) {
				next = after[m[1]:marks[j+1][0]]
				at := strings.Index(before[pos+1:], next)
				if at < 0 {
					break
				}
				end = pos + 1 + at
			}
			v := Value{after[m[0]:m[1]], before[pos:end]}
			// A placeholder from an earlier scan is not a finding.
			if v.Text != v.Placeholder && !slices.Contains(out, v) {
				out = append(out, v)
			}
			pos = end + len(next)
		}
	}
	return out
}
