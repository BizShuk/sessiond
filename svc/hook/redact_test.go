package hook

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func fire(t *testing.T, in string) map[string]any {
	t.Helper()
	var out bytes.Buffer
	if err := RunRedact(strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	if out.Len() == 0 {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(out.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestRedactToolOutput(t *testing.T) {
	out := fire(t, `{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_response":{"stdout":"DB_PASSWORD=hunter22\nok","stderr":"","interrupted":false,"isImage":false}}`)
	spec, _ := out["hookSpecificOutput"].(map[string]any)
	got, _ := spec["updatedToolOutput"].(map[string]any)
	if got["stdout"] != "DB_PASSWORD=[PASSWORD_1]\nok" || got["interrupted"] != false || len(got) != 4 {
		t.Errorf("the output must keep its shape: %v", got)
	}
	if spec["hookEventName"] != "PostToolUse" || out["decision"] != nil {
		t.Errorf("out: %v", out)
	}
}

func TestRedactPrompt(t *testing.T) {
	out := fire(t, `{"hook_event_name":"UserPromptSubmit","prompt":"密碼是 hunter22, 幫我登入"}`)
	reason, _ := out["reason"].(string)
	if out["decision"] != "block" || strings.Contains(reason, "hunter22") || !strings.Contains(reason, "密碼是 [PASSWORD_1], 幫我登入") {
		t.Errorf("out: %v", out)
	}
	if out["hookSpecificOutput"].(map[string]any)["suppressOriginalPrompt"] != true {
		t.Error("the message must not repeat the prompt")
	}
}

func TestRedactStaysQuiet(t *testing.T) {
	for _, in := range []string{
		`{"hook_event_name":"UserPromptSubmit","prompt":"寄給 ann@example.com"}`,
		`{"hook_event_name":"PostToolUse","tool_response":{"stdout":"ok"}}`,
		`{"hook_event_name":"PostToolUse"}`,
		`{"hook_event_name":"Stop","prompt":"password: hunter22"}`,
	} {
		if out := fire(t, in); out != nil {
			t.Errorf("%s: %v", in, out)
		}
	}
}
