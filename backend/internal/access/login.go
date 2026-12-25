package access

import (
	"regexp"
	"strings"
)

var (
	notDigit = regexp.MustCompile(`[^0-9]`)
	phoneBR  = regexp.MustCompile(`^55[1-9][1-9]9[0-9]{8}$`)
	phoneRaw = regexp.MustCompile(`^[0-9 ()+.\-]+$`)
)

// NormalizeEmail devolve o e-mail como é gravado; vazio se não parece um e-mail.
func NormalizeEmail(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if at := strings.IndexByte(s, '@'); at < 1 || at == len(s)-1 || strings.ContainsAny(s, " \t\r\n") {
		return ""
	}
	return s
}

// NormalizePhone devolve o celular brasileiro só com números e 55 na frente; vazio se não for um.
// Máscara, 0 antes do DDD e a falta do 55 não mudam o resultado: é sempre o mesmo login.
func NormalizePhone(s string) string {
	if !phoneRaw.MatchString(strings.TrimSpace(s)) {
		return ""
	}
	d := strings.TrimLeft(notDigit.ReplaceAllString(s, ""), "0")
	if len(d) == 11 { // DDD + celular; o DDD 55 (RS) também cai aqui
		d = "55" + d
	}
	if !phoneBR.MatchString(d) {
		return ""
	}
	return d
}

// ParseLogin separa o que a pessoa digitou para entrar: e-mail (tem @) ou celular.
func ParseLogin(s string) (email, phone string) {
	if strings.Contains(s, "@") {
		return NormalizeEmail(s), ""
	}
	return "", NormalizePhone(s)
}

// manages: quais perfis cada perfil pode cadastrar, alterar e desativar (D-14).
// Ninguém mexe em proprietário, e por isso ninguém mexe em si mesmo.
var manages = map[string]map[string]bool{
	"owner":   {"manager": true, "dispatcher": true, "attendant": true, "courier": true, "auditor": true},
	"manager": {"dispatcher": true, "attendant": true, "courier": true},
}

// Manages informa se quem tem o perfil actor pode mexer no login de quem tem o perfil target.
func Manages(actor, target string) bool { return manages[actor][target] }
