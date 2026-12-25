package access

import (
	"strings"
	"testing"
)

func TestNormalizePhone(t *testing.T) {
	const want = "5588999990000"
	for _, in := range []string{"88999990000", "(88) 99999-0000", "+55 88 99999-0000", "5588999990000", "088 99999 0000", " 88.99999.0000 "} {
		if got := NormalizePhone(in); got != want {
			t.Errorf("%q: esperava %s, veio %q", in, want, got)
		}
	}
	if got := NormalizePhone("55 99999-0000"); got != "5555999990000" {
		t.Errorf("DDD 55: veio %q", got)
	}
	for _, in := range []string{"", "8899990000", "999990000", "88 89999-0000", "10999990000", "88999990000 ramal 2", "+1 202 555 0100", "abc"} {
		if got := NormalizePhone(in); got != "" {
			t.Errorf("%q não é celular brasileiro, veio %q", in, got)
		}
	}
}

func TestParseLogin(t *testing.T) {
	if e, p := ParseLogin("  Ana@Loja.COM "); e != "ana@loja.com" || p != "" {
		t.Errorf("e-mail: %q %q", e, p)
	}
	if e, p := ParseLogin("(88) 99999-0000"); e != "" || p != "5588999990000" {
		t.Errorf("celular: %q %q", e, p)
	}
	for _, in := range []string{"", "@", "a@", "@b", "a b@c.d", "ana"} {
		if e, p := ParseLogin(in); e != "" || p != "" {
			t.Errorf("%q deveria ser inválido: %q %q", in, e, p)
		}
	}
}

func TestManages(t *testing.T) {
	allowed := map[string]string{
		"owner":   "manager dispatcher attendant courier auditor",
		"manager": "dispatcher attendant courier",
	}
	for _, actor := range append(Roles(), "", "desconhecido") {
		for _, target := range append(Roles(), "", "desconhecido") {
			want := false
			for _, r := range strings.Fields(allowed[actor]) {
				want = want || r == target
			}
			if Manages(actor, target) != want {
				t.Errorf("%q mexendo em %q: esperava %v", actor, target, want)
			}
		}
	}
}
