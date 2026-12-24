// Package sanitize replaces secrets inside agent data without changing its structure. JSON keeps
// every byte outside the string values that held a secret, because agents parse these files again.
package sanitize

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/bizshuk/securitysdk/svc/redact"
)

// DefaultCategories leaves out PII: names, mails and phone numbers are often the subject of a
// session, and hiding them would make it useless.
var DefaultCategories = []redact.Category{redact.CREDENTIAL, redact.PASSWORD}

// opaque are the keys of values that are not text: pictures, and signatures that must stay valid.
var opaque = map[string]bool{"data": true, "base64": true, "signature": true}

// maxWord is the longest run without a space that is still taken for text; beyond it is a blob.
const maxWord = 4000

// Text redacts plain text.
func Text(f *redact.Filter, text []byte) ([]byte, Result) {
	res := Result{f.Redact(string(text)), []string{string(text)}, []string{""}}
	if len(res.Findings) == 0 {
		return text, res
	}
	return []byte(res.Texts[0]), res
}

// JSON redacts the string values of one JSON document.
func JSON(f *redact.Filter, doc []byte) ([]byte, Result, error) {
	if !json.Valid(doc) {
		return nil, Result{}, fmt.Errorf("sanitize: not valid JSON")
	}
	return replace(f, doc, values(doc, 0, nil))
}

// JSONL redacts a file of one JSON document per line. All lines share their placeholders. A line
// that is not JSON, such as one cut off by a crash, is redacted as text.
func JSONL(f *redact.Filter, file []byte) ([]byte, Result, error) {
	var spans []span
	at := 0
	for line := range bytes.Lines(file) {
		body := bytes.TrimRight(line, "\r\n")
		switch {
		case len(body) == 0:
		case json.Valid(body):
			spans = values(body, at, spans)
		default:
			spans = append(spans, span{start: at, end: at + len(body), plain: true})
		}
		at += len(line)
	}
	return replace(f, file, spans)
}

// span is one text in a document: a JSON string with its quotes, or plain text.
type span struct {
	start, end int
	plain      bool
	key        string // of the JSON value, raw; empty for plain text
}

// values appends the string values of a valid JSON doc that starts at offset at.
func values(doc []byte, at int, out []span) []span {
	key := ""
	for i := 0; i < len(doc); i++ {
		if doc[i] != '"' {
			continue
		}
		start := i
		for i++; doc[i] != '"'; i++ {
			if doc[i] == '\\' {
				i++
			}
		}
		end := i + 1
		if rest := bytes.TrimLeft(doc[end:], " \t\r\n"); len(rest) > 0 && rest[0] == ':' {
			key = string(doc[start+1 : i])
			continue
		}
		if !opaque[key] {
			out = append(out, span{start: at + start, end: at + end, key: key})
		}
	}
	return out
}

func replace(f *redact.Filter, src []byte, spans []span) ([]byte, Result, error) {
	var kept []span
	var texts, keys []string
	for _, s := range spans {
		text := string(src[s.start:s.end])
		if !s.plain {
			if err := json.Unmarshal(src[s.start:s.end], &text); err != nil {
				return nil, Result{}, fmt.Errorf("sanitize: %w", err)
			}
		}
		if text == "" || len(text) > maxWord && !strings.ContainsAny(text[:maxWord], " \n") {
			continue
		}
		kept, texts, keys = append(kept, s), append(texts, text), append(keys, s.key)
	}
	res := Result{f.Redact(texts...), texts, keys}
	if len(res.Findings) == 0 {
		return src, res, nil
	}
	var out bytes.Buffer
	pos := 0
	for i, s := range kept {
		if res.Texts[i] == texts[i] {
			continue
		}
		out.Write(src[pos:s.start])
		if s.plain {
			out.WriteString(res.Texts[i])
		} else {
			var quoted bytes.Buffer
			enc := json.NewEncoder(&quoted)
			enc.SetEscapeHTML(false)
			if err := enc.Encode(res.Texts[i]); err != nil {
				return nil, Result{}, fmt.Errorf("sanitize: %w", err)
			}
			out.Write(bytes.TrimRight(quoted.Bytes(), "\n"))
		}
		pos = s.end
	}
	out.Write(src[pos:])
	return out.Bytes(), res, nil
}
