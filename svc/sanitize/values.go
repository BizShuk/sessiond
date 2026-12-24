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
	keys   []string // the JSON key of each text, empty when it has none
}

// Value is a secret that was found, in plain text. Never log it.
type Value struct {
	Placeholder, Text string
	Keys              []string // names it was assigned to, such as DB_PASSWORD; a guess from the text before it
}

// maxLead is how much text before a value is searched for its key.
const maxLead = 200

// keyName matches a name at the end of the text before a value: `NAME=`, `"name": "`, `name: Bearer `
// or `--name `. Quotes may be escaped, as in JSON inside a string.
var keyName = regexp.MustCompile(`(?:([\p{L}_][\p{L}\p{N}_.-]*)["'\\]*[ \t]*(?::=|=>|[:=])|--?(\p{L}[\p{L}\p{N}_-]*))[ \t]*["'\\]*(?i:(?:bearer|basic|token)[ \t]+)?$`)

// keyBefore returns the name that lead assigns a value to, or "".
func keyBefore(lead string) string {
	m := keyName.FindStringSubmatch(lead[max(0, len(lead)-maxLead):])
	if m == nil {
		return ""
	}
	return m[1] + m[2]
}

// earlier matches the placeholders of DefaultCategories.
var earlier = regexp.MustCompile(`\[(?:PASSWORD|OTP|PIN|PRIVATE_KEY|TOKEN|API_KEY|SECRET)_\d+\]`)

// Earlier lists the placeholders the texts already held. Their values are gone, so Text is empty.
func (r Result) Earlier() []Value {
	var out []Value
	for i, text := range r.before {
		for _, m := range earlier.FindAllStringIndex(text, -1) {
			out = add(out, Value{Placeholder: text[m[0]:m[1]]}, r.keyOf(i, m[0], m[1]))
		}
	}
	return out
}

// keyOf guesses the key of the value at start:end of text i.
func (r Result) keyOf(i, start, end int) string {
	lead := r.before[i][:start]
	if end == len(r.before[i]) && r.keys[i] != "" { // the value may be all the JSON string holds
		lead = r.keys[i] + ":" + lead
	}
	return keyBefore(lead)
}

// add puts v in out once, and collects its keys.
func add(out []Value, v Value, key string) []Value {
	at := slices.IndexFunc(out, func(o Value) bool { return o.Placeholder == v.Placeholder && o.Text == v.Text })
	if at < 0 {
		at = len(out)
		out = append(out, v)
	}
	if key != "" && !slices.Contains(out[at].Keys, key) {
		out[at].Keys = append(out[at].Keys, key)
	}
	return out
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
			v := Value{Placeholder: after[m[0]:m[1]], Text: before[pos:end]}
			// A placeholder from an earlier scan is not a finding.
			if v.Text != v.Placeholder {
				out = add(out, v, r.keyOf(i, pos, end))
			}
			pos = end + len(next)
		}
	}
	return out
}
