package sanitize

import (
	"strings"
	"testing"

	"github.com/bizshuk/securitysdk/svc/redact"
)

func filter(t *testing.T) *redact.Filter {
	t.Helper()
	f, err := redact.New(redact.WithCategories(DefaultCategories...))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestJSONLKeepsEverythingElse(t *testing.T) {
	in := `{"type":"user","n":1.50,"message":{"content":"run <b>\u4f60</b>"}}` + "\n" +
		`{"type":"user", "message":{"content":[{"type":"tool_result","content":"DB_PASSWORD=hunter22\nX=\"1\" <a>"}]},"signature":"password: hunter22"}` + "\n" +
		`{"later":"use hunter22 again","image":{"data":"hunter22"}}` + "\n" +
		`{"cut":"password: hunter22`
	want := `{"type":"user","n":1.50,"message":{"content":"run <b>\u4f60</b>"}}` + "\n" +
		`{"type":"user", "message":{"content":[{"type":"tool_result","content":"DB_PASSWORD=[PASSWORD_1]\nX=\"1\" <a>"}]},"signature":"password: hunter22"}` + "\n" +
		`{"later":"use [PASSWORD_1] again","image":{"data":"hunter22"}}` + "\n" +
		`{"cut":"password: [PASSWORD_1]`
	out, res, err := JSONL(filter(t), []byte(in))
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
	if res.Counts()["password.password"] != 3 {
		t.Errorf("counts: %v", res.Counts())
	}
	clean := `{"a":"nothing here"}` + "\n"
	if out, _, _ := JSONL(filter(t), []byte(clean)); string(out) != clean {
		t.Errorf("clean file changed: %q", out)
	}
}

func TestJSON(t *testing.T) {
	out, _, err := JSON(filter(t), []byte("{\n  \"a\\\"b\": \"x\",\n  \"note\": \"password: hunter22\"\n}\n"))
	if err != nil || string(out) != "{\n  \"a\\\"b\": \"x\",\n  \"note\": \"password: [PASSWORD_1]\"\n}\n" {
		t.Errorf("%v %s", err, out)
	}
	if _, _, err := JSON(filter(t), []byte(`{"a":`)); err == nil {
		t.Error("want an error for a broken document")
	}
	blob := `{"x":"` + strings.Repeat("A1b2", 2000) + `"}`
	if out, _, _ := JSON(filter(t), []byte(blob)); string(out) != blob {
		t.Error("a blob must stay as it is")
	}
}
