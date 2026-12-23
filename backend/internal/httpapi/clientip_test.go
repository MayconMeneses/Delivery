package httpapi

import (
	"net/http/httptest"
	"net/netip"
	"testing"
)

// O endereço decide o limite de tentativas de login: atrás do proxy cada pessoa conta separada, e
// ninguém escolhe o próprio endereço inventando o cabeçalho.
func TestClientIP(t *testing.T) {
	proxy := netip.MustParseAddr("172.30.250.10")
	for _, tc := range []struct {
		name  string
		proxy netip.Addr
		peer  string
		xff   []string
		want  string
	}{
		{"pelo proxy", proxy, "172.30.250.10:5000", []string{"203.0.113.7"}, "203.0.113.7"},
		{"proxy em IPv4 mapeado", proxy, "[::ffff:172.30.250.10]:5000", []string{"203.0.113.7"}, "203.0.113.7"},
		{"cliente inventou antes do proxy", proxy, "172.30.250.10:5000", []string{"1.1.1.1, 203.0.113.7"}, "203.0.113.7"},
		{"cabeçalho repetido", proxy, "172.30.250.10:5000", []string{"1.1.1.1", "203.0.113.7"}, "203.0.113.7"},
		{"IPv6 sem zona", proxy, "172.30.250.10:5000", []string{"fe80::1%qualquer"}, "fe80::1"},
		{"lixo no cabeçalho", proxy, "172.30.250.10:5000", []string{"não-é-ip"}, "172.30.250.10"},
		{"proxy sem cabeçalho", proxy, "172.30.250.10:5000", nil, "172.30.250.10"},
		{"conexão direta forjada", proxy, "172.30.250.11:5000", []string{"203.0.113.7"}, "172.30.250.11"},
		{"nenhum proxy configurado", netip.Addr{}, "172.30.250.10:5000", []string{"203.0.113.7"}, "172.30.250.10"},
	} {
		s := &server{cfg: Config{TrustedProxy: tc.proxy}}
		r := httptest.NewRequest("POST", "/", nil)
		r.RemoteAddr = tc.peer
		for _, v := range tc.xff {
			r.Header.Add("X-Forwarded-For", v)
		}
		if got := s.clientIP(r); got != tc.want {
			t.Errorf("%s: %q, esperava %q", tc.name, got, tc.want)
		}
	}
}
