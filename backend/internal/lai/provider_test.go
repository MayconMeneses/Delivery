package lai

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeProvider struct {
	calls int
	out   []Suggestion
	err   error
}

func (f *fakeProvider) Name() string { return "fake" }
func (f *fakeProvider) Search(context.Context, Query) ([]Suggestion, error) {
	f.calls++
	return f.out, f.err
}

func TestCompleteUsesProviderOnlyWithoutStrongInternal(t *testing.T) {
	q := Query{Text: "rua x", Limit: 3}
	strong := []Suggestion{{Ref: "street:1", Strength: "strong"}}
	weak := []Suggestion{{Ref: "street:2", Strength: "weak"}}

	if r := Complete(context.Background(), nil, q, weak); r.Provider.Status != ProviderNotConfigured || len(r.Suggestions) != 1 {
		t.Fatalf("sem provedor: %+v", r)
	}

	p := &fakeProvider{out: []Suggestion{{Ref: "p:1"}, {Ref: "p:2"}, {Ref: "p:3"}}}
	if r := Complete(context.Background(), p, q, strong); r.Provider.Status != ProviderNotNeeded || p.calls != 0 {
		t.Fatalf("resultado forte interno não deveria chamar o provedor: %+v calls=%d", r, p.calls)
	}

	r := Complete(context.Background(), p, q, weak)
	if r.Provider.Status != ProviderUsed || p.calls != 1 {
		t.Fatalf("provedor deveria ser usado: %+v", r)
	}
	if len(r.Suggestions) != 3 || r.Suggestions[0].Ref != "street:2" {
		t.Fatalf("interno primeiro e limite respeitado: %+v", r.Suggestions)
	}
	for _, s := range r.Suggestions[1:] {
		if s.Source != "provider" || s.Kind != "provider" || s.Strength != "weak" {
			t.Fatalf("sugestão externa sem marcação de origem: %+v", s)
		}
	}

	bad := &fakeProvider{err: errors.New("fora do ar")}
	r = Complete(context.Background(), bad, q, weak)
	if r.Provider.Status != ProviderUnavailable || len(r.Suggestions) != 1 {
		t.Fatalf("falha do provedor deve manter o resultado interno e avisar: %+v", r)
	}
}

func TestParseQuery(t *testing.T) {
	cases := []struct{ in, text, num string }{
		{"Av. Dr. Antônio 250", "Av. Dr. Antônio", "250"},
		{"rua das flores, 12B", "rua das flores", "12B"},
		{"rua das flores nº 7", "rua das flores", "7"},
		{"  rua   7  de setembro  ", "rua 7 de setembro", ""},
		{"BR 101", "BR 101", ""}, // texto curto antes do número: não separa
	}
	for _, c := range cases {
		q, err := ParseQuery(c.in, "")
		if err != nil || q.Text != c.text || q.NumberHint != c.num {
			t.Errorf("ParseQuery(%q) = %q, %q, %v; quer %q, %q", c.in, q.Text, q.NumberHint, err, c.text, c.num)
		}
	}
	for _, bad := range []string{"", "ab", "   ", strings.Repeat("rua ", 31)} {
		if _, err := ParseQuery(bad, ""); err == nil {
			t.Errorf("ParseQuery(%q) deveria recusar", bad)
		}
	}
}
