package cmd

import (
	"slices"
	"testing"
)

func TestTakeShowFull(t *testing.T) {
	for _, c := range []struct {
		show     string
		args     []string
		wantShow string
		wantArgs []string
		wantErr  bool
	}{
		{"", []string{"s1"}, "", []string{"s1"}, false},
		{"open", []string{"s1"}, "open", []string{"s1"}, false},
		{"open", []string{"full"}, "full", nil, false},
		{"open", []string{"full", "s1"}, "full", []string{"s1"}, false},
		{"full", nil, "full", nil, false},
		{"all", nil, "", nil, true},
		{"open", []string{"s1", "s2"}, "", nil, true},
	} {
		show, args, err := takeShowFull(c.show, c.args)
		if show != c.wantShow || !slices.Equal(args, c.wantArgs) || (err != nil) != c.wantErr {
			t.Errorf("%+v: got %q %q %v", c, show, args, err)
		}
	}
}
