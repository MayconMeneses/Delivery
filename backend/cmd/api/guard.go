package main

import (
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
)

// settings: o que a trava de produção confere antes de a API subir.
type settings struct {
	Addr         string
	DSN          string
	CookieSecure bool
	CookieName   string
	Origins      []string
}

// Senhas de desenvolvimento (deploy/docker-compose.yml) nunca valem fora da máquina local.
var devPassword = regexp.MustCompile(`^dev_[a-z]+_pw$`)

// loopback: escuta só nesta máquina (desenvolvimento, ensaios e teste de carga).
func loopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// checkSettings devolve os motivos para a API não subir. Escutando só em loopback vale a configuração
// de desenvolvimento; fora dela (contêiner, servidor) a sessão precisa de cookie Secure com prefixo
// __Host-, as origens precisam ser HTTPS e o banco não pode usar senha de desenvolvimento.
func checkSettings(s settings) []string {
	var bad []string
	if s.CookieSecure && !strings.HasPrefix(s.CookieName, "__Host-") {
		bad = append(bad, "com DELIVERY_COOKIE_SECURE=1 o nome do cookie precisa começar com __Host- (ex.: __Host-session)")
	}
	if loopback(s.Addr) {
		return bad
	}
	if !s.CookieSecure {
		bad = append(bad, "fora de localhost é obrigatório DELIVERY_COOKIE_SECURE=1")
	}
	if len(s.Origins) == 0 {
		bad = append(bad, "fora de localhost é obrigatório DELIVERY_ALLOWED_ORIGINS com a origem HTTPS do painel")
	}
	for _, o := range s.Origins {
		if u, err := url.Parse(o); err != nil || u.Scheme != "https" || u.Host == "" {
			bad = append(bad, fmt.Sprintf("origem %q: fora de localhost só origens https://", o))
		}
	}
	if c, err := pgx.ParseConfig(s.DSN); err != nil {
		bad = append(bad, "DELIVERY_APP_DSN inválida")
	} else if c.Password == "" || devPassword.MatchString(c.Password) {
		bad = append(bad, "DELIVERY_APP_DSN usa senha vazia ou de desenvolvimento; use a senha do ambiente")
	}
	return bad
}
