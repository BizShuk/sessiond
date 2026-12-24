package sanitize

import (
	"slices"
	"testing"
)

func TestValues(t *testing.T) {
	in := `{"a":"\u4f60 password: hunter22\nDB_PASSWORD=tiger4455 end"}` + "\n" +
		`{"b":"hunter22 and [PASSWORD_1] stay"}` + "\n"
	_, res, err := JSONL(filter(t), []byte(in))
	if err != nil {
		t.Fatal(err)
	}
	want := []Value{{"[PASSWORD_1]", "hunter22"}, {"[PASSWORD_2]", "tiger4455"}}
	if got := res.Values(); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if _, res := Text(filter(t), []byte("nothing")); res.Values() != nil {
		t.Error("want no values for a clean text")
	}
}
