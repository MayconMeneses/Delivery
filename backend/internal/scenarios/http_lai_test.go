package scenarios

import (
	"context"
	"errors"
	"net/url"
	"testing"

	"github.com/delivery/backend/internal/lai"
)

type stubGeocoder struct {
	calls int
	fail  bool
}

func (s *stubGeocoder) Name() string { return "stub" }
func (s *stubGeocoder) Search(context.Context, lai.Query) ([]lai.Suggestion, error) {
	s.calls++
	if s.fail {
		return nil, errors.New("fora do ar")
	}
	lat, lng := -10.0, -50.0
	return []lai.Suggestion{{Ref: "stub:1", Label: "Rua Externa, Cidade", Street: "Rua Externa", City: "Cidade",
		State: "SP", Lat: &lat, Lng: &lng, Precision: "street"}}, nil
}

type searchResult struct {
	Suggestions []lai.Suggestion `json:"suggestions"`
	NumberHint  string           `json:"number_hint"`
	Provider    struct {
		Status string `json:"status"`
	} `json:"provider"`
}

func TestHTTPAddressSearchAndProvenance(t *testing.T) {
	f := newFixture(t, "http-lai")
	g := loadGazetteer(t)
	geo := &stubGeocoder{}
	srv := newAPIWith(t, nil, geo)
	owner := newClient(t, srv)
	expect(t, owner.login(f.ownerEmail, testPassword), 200, "login")

	get := func(q string) searchResult {
		t.Helper()
		r := owner.do("GET", "/api/v1/lai/search?q="+url.QueryEscape(q)+"&city_id="+g.cityID, nil, "", nil)
		expect(t, r, 200, "buscar "+q)
		var out searchResult
		r.json(t, &out)
		return out
	}

	// Resultado forte na base: o provedor não é chamado.
	res := get("Av. Dr. Antônio Fictício, 250")
	if len(res.Suggestions) == 0 || res.Suggestions[0].Ref != "street:"+g.avenueID || res.NumberHint != "250" ||
		res.Provider.Status != "not_needed" || geo.calls != 0 {
		t.Fatalf("busca forte: %+v calls=%d", res, geo.calls)
	}

	// Sem resultado forte: provedor consultado, sugestão marcada como externa e fraca.
	res = get("rua totalmente desconhecida")
	if res.Provider.Status != "used" || geo.calls != 1 {
		t.Fatalf("provedor deveria ser usado: %+v", res)
	}
	last := res.Suggestions[len(res.Suggestions)-1]
	if last.Source != "provider" || last.Strength != "weak" {
		t.Fatalf("sugestão externa sem marcação: %+v", last)
	}

	// Provedor fora do ar: a busca continua respondendo e avisa.
	geo.fail = true
	if res = get("rua totalmente desconhecida"); res.Provider.Status != "unavailable" {
		t.Fatalf("indisponibilidade deveria aparecer: %+v", res)
	}

	expect(t, owner.do("GET", "/api/v1/lai/search?q=ab", nil, "", nil), 422, "busca curta demais")
	expect(t, owner.do("GET", "/api/v1/lai/search?q=rua+x&city_id=nao-e-uuid", nil, "", nil), 422, "cidade inválida")

	// Correção privada pela API e uso dela num endereço.
	r := owner.do("POST", "/api/v1/lai/corrections", map[string]any{
		"text": "Condomínio do Lago", "street_id": g.flowersID, "lat": -23.51, "lng": -46.61,
	}, "corr-http-0001", nil)
	expect(t, r, 201, "registrar correção")
	var corr lai.Correction
	r.json(t, &corr)

	r = owner.do("POST", "/api/v1/customers/"+f.customer.ID+"/addresses", map[string]any{
		"street": "Rua das Flores", "number": "10", "city": "Cidade", "state": "SP",
		"lat": -23.51, "lng": -46.61, "source": "correction", "source_ref": "correction:" + corr.ID,
	}, "addr-http-corr-0001", nil)
	expect(t, r, 201, "endereço a partir da correção")
	var a struct {
		Source, Precision, Quality string
	}
	r.json(t, &a)
	if a.Source != "correction" || a.Precision != "point" || a.Quality != "approximate" {
		t.Fatalf("proveniência do endereço: %+v", a)
	}

	expect(t, owner.do("POST", "/api/v1/customers/"+f.customer.ID+"/addresses", map[string]any{
		"street": "Rua Externa", "city": "Cidade", "state": "SP", "lat": -10.0, "lng": -50.0,
		"source": "provider", "source_ref": "stub:1",
	}, "addr-http-prov-0001", nil), 422, "endereço de provedor sem D-03")

	// Sem sessão não há busca.
	anon := newClient(t, srv)
	expect(t, anon.do("GET", "/api/v1/lai/search?q=rua+das+flores", nil, "", nil), 401, "busca sem sessão")
}
