package main

import (
	"os/exec"
	"reflect"
	"testing"
)

func TestSplitTerse(t *testing.T) {
	cases := []struct {
		in   string
		want []string
	}{
		{"wifi:connected:MyAP", []string{"wifi", "connected", "MyAP"}},
		{"wifi:connected:Has\\:Colon", []string{"wifi", "connected", "Has:Colon"}},
		{"ethernet:connected:Back\\\\slash", []string{"ethernet", "connected", "Back\\slash"}},
		{"a:b:", []string{"a", "b", ""}},
		{"solo", []string{"solo"}},
		{"", []string{""}},
	}
	for _, c := range cases {
		if got := splitTerse(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("splitTerse(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// shQuote must survive a real shell: the quoted value round-trips unchanged.
func TestShQuote(t *testing.T) {
	for _, s := range []string{"plain", "with space", "it's", "a;b", "$(rm -rf x)", ""} {
		cmd := exec.Command("sh", "-c", "printf '%s' "+shQuote(s))
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("shQuote(%q): %v", s, err)
		}
		if string(out) != s {
			t.Errorf("shQuote(%q) round-trips to %q, want %q", s, out, s)
		}
	}
}
