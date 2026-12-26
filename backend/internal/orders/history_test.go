package orders

import (
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/delivery/backend/internal/platform/apperr"
)

func TestParseTerm(t *testing.T) {
	for raw, want := range map[string]searchTerm{
		"":                       {},
		"  Conceição ":           {name: "Conceição"},
		"João 2":                 {name: "João 2"},
		"123":                    {name: "123"},
		"9999":                   {name: "9999", phone: "9999"},
		"(88) 99999-1414":        {name: "(88) 99999-1414", phone: "88999991414"},
		"+55 88 99999-1414":      {name: "+55 88 99999-1414", phone: "88999991414"},
		"#a1":                    {name: "#a1", code: "a1"},
		"#A1B2C3":                {name: "#A1B2C3", code: "a1b2c3"},
		"A1B2C3":                 {name: "A1B2C3", code: "a1b2c3"},
		"#1234":                  {name: "#1234", code: "1234"},
		"123456":                 {name: "123456", phone: "123456", code: "123456"},
		"Ada":                    {name: "Ada"},
		"%":                      {name: "%"},
		"#":                      {name: "#"},
		strings.Repeat("á", 100): {name: strings.Repeat("á", 100)},
	} {
		if got, err := parseTerm(raw); err != nil || got != want {
			t.Errorf("%q: %+v %v", raw, got, err)
		}
	}
	for _, raw := range []string{strings.Repeat("a", 101), "a\xff"} {
		if _, err := parseTerm(raw); !errors.Is(err, apperr.ErrInvalid) {
			t.Errorf("%q aceito: %v", raw, err)
		}
	}
}

func TestParseHistoryPeriod(t *testing.T) {
	for _, c := range []struct {
		from, to string
		ok       bool
	}{
		{"", "", true}, {"2026-01-01", "2026-01-01", true}, {"2026-01-01", "2027-01-01", true},
		{"2026-01-01", "2027-01-02", false}, {"2026-01-02", "2026-01-01", false},
		{"2026-01-01", "", false}, {"", "2026-01-01", false}, {"01/01/2026", "2026-01-02", false}, {"1999-01-01", "1999-01-02", false},
	} {
		if _, err := ParseHistory(c.from, c.to, "", ""); (err == nil) != c.ok || err != nil && !errors.Is(err, apperr.ErrInvalid) {
			t.Errorf("%s a %s: %v", c.from, c.to, err)
		}
	}
}

func TestCursor(t *testing.T) {
	c := cursor{at: time.Date(2026, 12, 26, 3, 0, 0, 123456000, time.UTC), id: "0a1b2c3d-0000-4000-8000-000000000001"}
	got, err := parseCursor(c.String())
	if err != nil || !got.at.Equal(c.at) || got.id != c.id {
		t.Fatalf("%+v %v", got, err)
	}
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	for _, raw := range []string{"x", "%%%", enc("2026-12-26T03:00:00Z"), enc("|" + c.id), enc("2026-12-26T03:00:00Z|1"), enc("0001-01-01T00:00:00Z|" + c.id)} {
		if _, err := parseCursor(raw); !errors.Is(err, apperr.ErrInvalid) {
			t.Errorf("%q aceita: %v", raw, err)
		}
	}
}
