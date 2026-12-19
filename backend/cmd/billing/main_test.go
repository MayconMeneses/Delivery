package main

import "testing"

func TestReais(t *testing.T) {
	ok := map[string]int64{"99,90": 9990, "99.90": 9990, "99": 9900, "99,9": 9990, "0,05": 5, " 120 ": 12000}
	for in, want := range ok {
		if got, err := reais(in); err != nil || got != want {
			t.Errorf("reais(%q) = %d, %v; esperava %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "abc", "-1", "1,999", "1,-5", "9,9,9", "2000000"} {
		if got, err := reais(in); err == nil {
			t.Errorf("reais(%q) aceitou: %d", in, got)
		}
	}
}
