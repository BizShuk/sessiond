package sanitize

import (
	"reflect"
	"testing"
)

func TestValues(t *testing.T) {
	in := `{"a":"\u4f60 password: hunter22\nDB_PASSWORD=tiger4455 end"}` + "\n" +
		`{"b":"hunter22 and [PASSWORD_1] stay"}` + "\n" +
		`{"db_pass":"tiger4455"}` + "\n"
	_, res, err := JSONL(filter(t), []byte(in))
	if err != nil {
		t.Fatal(err)
	}
	want := []Value{{"[PASSWORD_1]", "hunter22", []string{"password"}}, {"[PASSWORD_2]", "tiger4455", []string{"DB_PASSWORD", "db_pass"}}}
	if got := res.Values(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if _, res := Text(filter(t), []byte("nothing")); res.Values() != nil {
		t.Error("want no values for a clean text")
	}
}

func TestKeyBefore(t *testing.T) {
	for lead, want := range map[string]string{
		"export API_KEY=":        "API_KEY",
		`{"api_key": "`:          "api_key",
		`{\"api_key\": \"`:       "api_key",
		"Authorization: Bearer ": "Authorization",
		"mysql --password ":      "password",
		"--db-pass='":            "db-pass",
		"token := \"":            "token",
		"密碼: ":                   "密碼",
		"see https://":           "",
		"my key is ":             "",
		"":                       "",
	} {
		if got := keyBefore(lead); got != want {
			t.Errorf("%q: got %q, want %q", lead, got, want)
		}
	}
}
