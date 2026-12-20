package main

import (
	"strings"
	"testing"
)

func TestCheckSettings(t *testing.T) {
	const prodDSN = "postgres://delivery_app:senha-ficticia-do-ambiente@db:5432/delivery?sslmode=disable"
	const devDSN = "postgres://delivery_app:dev_app_pw@[::1]:5433/delivery?sslmode=disable"
	prod := settings{Addr: ":8080", DSN: prodDSN, CookieSecure: true, CookieName: "__Host-session",
		Origins: []string{"https://painel.exemplo.com.br"}}

	ok := []struct {
		name string
		s    settings
	}{
		{"desenvolvimento em 127.0.0.1", settings{Addr: "127.0.0.1:8090", DSN: devDSN, Origins: []string{"http://localhost:5173"}}},
		{"desenvolvimento em [::1]", settings{Addr: "[::1]:8090", DSN: devDSN}},
		{"desenvolvimento em localhost", settings{Addr: "localhost:8080", DSN: devDSN}},
		{"produção completa", prod},
	}
	for _, c := range ok {
		if bad := checkSettings(c.s); len(bad) > 0 {
			t.Errorf("%s: recusado sem motivo: %v", c.name, bad)
		}
	}

	with := func(f func(*settings)) settings {
		s := prod
		s.Origins = append([]string(nil), prod.Origins...)
		f(&s)
		return s
	}
	refused := []struct {
		name string
		s    settings
		want string
	}{
		{"cookie sem Secure fora de localhost", with(func(s *settings) { s.CookieSecure = false; s.CookieName = "" }), "DELIVERY_COOKIE_SECURE=1"},
		{"Secure sem __Host-", with(func(s *settings) { s.CookieName = "session" }), "__Host-"},
		{"Secure sem __Host- até em localhost", settings{Addr: "127.0.0.1:8080", DSN: devDSN, CookieSecure: true}, "__Host-"},
		{"origem http", with(func(s *settings) { s.Origins = []string{"http://painel.exemplo.com.br"} }), "só origens https"},
		{"sem origem", with(func(s *settings) { s.Origins = nil }), "DELIVERY_ALLOWED_ORIGINS"},
		{"senha de desenvolvimento", with(func(s *settings) { s.DSN = strings.Replace(prodDSN, "senha-ficticia-do-ambiente", "dev_app_pw", 1) }), "desenvolvimento"},
		{"senha do migrador de desenvolvimento", with(func(s *settings) {
			s.DSN = strings.Replace(prodDSN, "senha-ficticia-do-ambiente", "dev_migrator_pw", 1)
		}), "desenvolvimento"},
		{"sem senha", with(func(s *settings) { s.DSN = "postgres://delivery_app@db:5432/delivery" }), "senha vazia"},
		{"todas as interfaces", with(func(s *settings) { s.Addr = "0.0.0.0:8080"; s.CookieSecure = false; s.CookieName = "" }), "DELIVERY_COOKIE_SECURE=1"},
		{"IP da rede", with(func(s *settings) { s.Addr = "10.0.0.5:8080"; s.CookieSecure = false; s.CookieName = "" }), "DELIVERY_COOKIE_SECURE=1"},
	}
	for _, c := range refused {
		bad := checkSettings(c.s)
		if !strings.Contains(strings.Join(bad, " | "), c.want) {
			t.Errorf("%s: esperava recusa com %q, veio %v", c.name, c.want, bad)
		}
	}
}
