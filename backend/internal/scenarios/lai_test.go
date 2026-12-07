package scenarios

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/customers"
	"github.com/delivery/backend/internal/lai"
	"github.com/delivery/backend/internal/orders"
	"github.com/delivery/backend/internal/platform/apperr"
	"github.com/delivery/backend/internal/platform/db"
	"github.com/delivery/backend/internal/platform/ids"
)

// gazetteer é uma base fictícia, única por teste (cidade própria), carregada pelo migrator.
type gazetteer struct {
	cityID, districtID, avenueID, flowersID, ruralID string
}

// Ponto assimétrico de propósito: troca de lat/lng vira erro visível.
var avenueLat, avenueLng = -23.5, -46.6

func loadGazetteer(t *testing.T) gazetteer {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, env("DELIVERY_MIGRATOR_DSN", "postgres://delivery_migrator:dev_migrator_pw@localhost:5433/delivery_test?sslmode=disable"))
	if err != nil {
		t.Fatalf("conectar como migrator: %v", err)
	}
	defer conn.Close(ctx)
	o := lai.Origin{Source: "fictitious_seed", Ref: "teste", License: "dados fictícios de teste"}
	var g gazetteer
	err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		if err := lai.BeginLoad(ctx, tx); err != nil {
			return err
		}
		var err error
		if g.cityID, err = lai.InsertLocality(ctx, tx, o, "city", "Cidade Fictícia "+ids.New()[:6], "", "SP", nil, nil); err != nil {
			return err
		}
		if g.districtID, err = lai.InsertLocality(ctx, tx, o, "district", "Jardim das Acácias", g.cityID, "", nil, nil); err != nil {
			return err
		}
		if g.ruralID, err = lai.InsertLocality(ctx, tx, o, "rural_locality", "Sítio Boa Esperança", g.cityID, "", nil, nil); err != nil {
			return err
		}
		if g.avenueID, err = lai.InsertStreet(ctx, tx, o, g.cityID, g.districtID, "Avenida Doutor Antônio Fictício", "00000-000", &avenueLat, &avenueLng); err != nil {
			return err
		}
		if g.flowersID, err = lai.InsertStreet(ctx, tx, o, g.cityID, "", "Rua das Flores", "", nil, nil); err != nil {
			return err
		}
		return lai.InsertAlias(ctx, tx, o, g.avenueID, "", "Avenida do Mercado", "popular")
	})
	if err != nil {
		t.Fatalf("carregar base fictícia: %v", err)
	}
	return g
}

func search(t *testing.T, f fixture, text, cityID string) ([]lai.Suggestion, lai.Query) {
	t.Helper()
	q, err := lai.ParseQuery(text, cityID)
	if err != nil {
		t.Fatalf("ParseQuery(%q): %v", text, err)
	}
	var out []lai.Suggestion
	err = db.InTenant(context.Background(), appPool, f.dispatcher, func(tx pgx.Tx) error {
		var e error
		out, e = lai.Search(context.Background(), tx, q)
		return e
	})
	if err != nil {
		t.Fatalf("buscar %q: %v", text, err)
	}
	return out, q
}

func find(s []lai.Suggestion, ref string) *lai.Suggestion {
	for i := range s {
		if s[i].Ref == ref {
			return &s[i]
		}
	}
	return nil
}

func TestLAINormalization(t *testing.T) {
	var got string
	err := appPool.QueryRow(context.Background(),
		`SELECT app.lai_norm('  Av. Dr.  ANTÔNIO   Fictício, Jd. São João ')`).Scan(&got)
	if err != nil {
		t.Fatal(err)
	}
	if want := "avenida doutor antonio ficticio jardim sao joao"; got != want {
		t.Fatalf("lai_norm = %q, quer %q", got, want)
	}
}

func TestLAISearchToleratesAbbreviationsAccentsAndTypos(t *testing.T) {
	f := newFixture(t, "lai-busca")
	g := loadGazetteer(t)

	s, q := search(t, f, "av dr antonio ficticio 250", g.cityID)
	if len(s) == 0 || s[0].Ref != "street:"+g.avenueID || s[0].Strength != "strong" || q.NumberHint != "250" {
		t.Fatalf("abreviações e número: %+v (número %q)", s, q.NumberHint)
	}
	if s[0].Lat == nil || *s[0].Lat != avenueLat || *s[0].Lng != avenueLng || s[0].Precision != lai.PrecisionStreet {
		t.Fatalf("ponto ou precisão errados (troca de eixo?): %+v", s[0])
	}
	if s[0].District != "Jardim das Acácias" || s[0].State != "SP" {
		t.Fatalf("bairro/UF ausentes: %+v", s[0])
	}

	s, _ = search(t, f, "rua das flroes", g.cityID)
	if find(s, "street:"+g.flowersID) == nil {
		t.Fatalf("erro de digitação não encontrou a rua: %+v", s)
	}
	if fl := find(s, "street:"+g.flowersID); fl.Lat != nil || fl.Precision != lai.PrecisionStreet {
		t.Fatalf("rua sem ponto não pode ganhar coordenada inventada: %+v", fl)
	}

	s, _ = search(t, f, "avenida do mercado", g.cityID)
	if a := find(s, "street:"+g.avenueID); a == nil || a.MatchedVia != "Avenida do Mercado" {
		t.Fatalf("apelido popular não encontrou a avenida: %+v", s)
	}

	s, _ = search(t, f, "sitio boa esperanca", g.cityID)
	if r := find(s, "locality:"+g.ruralID); r == nil || r.Kind != "locality" || r.Precision != lai.PrecisionLocality {
		t.Fatalf("localidade rural não encontrada: %+v", s)
	}

	if s, _ = search(t, f, "qwzx kplm vbnt", g.cityID); len(s) != 0 {
		t.Fatalf("texto sem relação não deveria sugerir nada: %+v", s)
	}
}

func TestLAICorrectionsStayPrivatePerTenant(t *testing.T) {
	a := newFixture(t, "lai-a")
	b := newFixture(t, "lai-b")
	g := loadGazetteer(t)
	ctx := context.Background()

	var corr lai.Correction
	err := db.InTenant(ctx, appPool, a.dispatcher, func(tx pgx.Tx) error {
		var e error
		corr, e = lai.AddCorrection(ctx, tx, a.ownerID, lai.CorrectionInput{
			Text: "Condomínio do Lago", StreetID: g.flowersID, Lat: -23.51, Lng: -46.61, Note: "portaria 2",
		})
		return e
	})
	if err != nil {
		t.Fatalf("registrar correção: %v", err)
	}

	s, _ := search(t, a, "condominio do lago", g.cityID)
	c := find(s, "correction:"+corr.ID)
	if c == nil || c.Precision != lai.PrecisionPoint || c.Street != "Rua das Flores" || *c.Lat != -23.51 || *c.Lng != -46.61 {
		t.Fatalf("tenant A não vê a própria correção: %+v", s)
	}
	if s, _ = search(t, b, "condominio do lago", g.cityID); find(s, "correction:"+corr.ID) != nil {
		t.Fatalf("correção do tenant A vazou para o tenant B: %+v", s)
	}

	// B também não consegue usar a correção de A como origem de endereço.
	err = db.InTenant(ctx, appPool, b.dispatcher, func(tx pgx.Tx) error {
		lat, lng := -23.51, -46.61
		_, e := customers.AddAddress(ctx, tx, b.ownerID, b.customer.ID, customers.AddressInput{
			Street: "Rua das Flores", City: "Cidade", State: "SP", Lat: &lat, Lng: &lng,
			Source: "correction", SourceRef: "correction:" + corr.ID,
		})
		return e
	})
	if !errors.Is(err, apperr.ErrInvalid) {
		t.Fatalf("tenant B usou correção de A: %v", err)
	}

	// Correção sem rua/localidade conhecida é recusada.
	err = db.InTenant(ctx, appPool, a.dispatcher, func(tx pgx.Tx) error {
		_, e := lai.AddCorrection(ctx, tx, a.ownerID, lai.CorrectionInput{Text: "Lugar solto", Lat: -23.5, Lng: -46.6})
		return e
	})
	if !errors.Is(err, apperr.ErrInvalid) {
		t.Fatalf("correção sem referência deveria ser recusada: %v", err)
	}
}

func TestLAIGlobalBaseIsReadOnly(t *testing.T) {
	f := newFixture(t, "lai-ro")
	g := loadGazetteer(t)
	ctx := context.Background()

	// A aplicação não escreve na base global (nem dado pessoal chega lá por este caminho).
	for _, stmt := range []string{
		`INSERT INTO app.lai_streets (city_id, name, source, license) VALUES ('` + g.cityID + `', 'Rua Nova', 'import', 'x')`,
		`UPDATE app.lai_streets SET name = 'Outro nome' WHERE id = '` + g.flowersID + `'`,
		`DELETE FROM app.lai_aliases WHERE street_id = '` + g.avenueID + `'`,
	} {
		err := db.InTenant(ctx, appPool, f.dispatcher, func(tx pgx.Tx) error {
			_, e := tx.Exec(ctx, stmt)
			return apperr.FromDB(e)
		})
		if !errors.Is(err, apperr.ErrForbidden) {
			t.Fatalf("delivery_app conseguiu alterar a base global (%s): %v", stmt[:20], err)
		}
	}

	// Nem o migrator escreve sem marcar a transação de carga.
	conn, err := pgx.Connect(ctx, env("DELIVERY_MIGRATOR_DSN", "postgres://delivery_migrator:dev_migrator_pw@localhost:5433/delivery_test?sslmode=disable"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	_, err = conn.Exec(ctx, `INSERT INTO app.lai_localities (kind, name, source, license) VALUES ('city', 'Sem carga', 'import', 'x')`)
	if !errors.Is(apperr.FromDB(err), apperr.ErrForbidden) {
		t.Fatalf("carga sem app.lai_loader deveria ser barrada pelo RLS: %v", err)
	}
}

func TestAddressProvenanceAndSnapshot(t *testing.T) {
	f := newFixture(t, "lai-prov")
	g := loadGazetteer(t)
	ctx := context.Background()
	lat, lng := avenueLat, avenueLng

	add := func(in customers.AddressInput) (customers.Address, error) {
		var a customers.Address
		err := db.InTenant(ctx, appPool, f.dispatcher, func(tx pgx.Tx) error {
			var e error
			a, e = customers.AddAddress(ctx, tx, f.ownerID, f.customer.ID, in)
			return e
		})
		return a, err
	}
	base := customers.AddressInput{Street: "Avenida Doutor Antônio Fictício", Number: "250", City: "Cidade", State: "SP",
		Lat: &lat, Lng: &lng, Source: "lai", SourceRef: "street:" + g.avenueID}

	a, err := add(base)
	if err != nil {
		t.Fatalf("endereço vindo da base: %v", err)
	}
	if a.Source != "lai" || a.Precision != "street" || a.Quality != "approximate" || *a.Lat != avenueLat || *a.Lng != avenueLng {
		t.Fatalf("proveniência errada: %+v", a)
	}

	confirmed := base
	confirmed.LocationConfirmed = true
	if c, err := add(confirmed); err != nil || c.Precision != "point" || c.Quality != "confirmed_manual" {
		t.Fatalf("marcador conferido deveria virar ponto confirmado: %+v %v", c, err)
	}

	for name, in := range map[string]customers.AddressInput{
		"provedor sem D-03":      {Street: "X", City: "Y", Lat: &lat, Lng: &lng, Source: "provider", SourceRef: "p:1"},
		"manual com referência":  {Street: "X", City: "Y", Source: "manual", SourceRef: "street:" + g.avenueID},
		"referência inexistente": {Street: "X", City: "Y", Lat: &lat, Lng: &lng, Source: "lai", SourceRef: "street:" + ids.New()},
		"origem x tipo trocados": {Street: "X", City: "Y", Lat: &lat, Lng: &lng, Source: "correction", SourceRef: "street:" + g.avenueID},
		"origem desconhecida":    {Street: "X", City: "Y", Source: "gps"},
	} {
		if _, err := add(in); !errors.Is(err, apperr.ErrInvalid) {
			t.Errorf("%s: esperava recusa, veio %v", name, err)
		}
	}

	// O pedido guarda a origem no snapshot.
	var o orders.Order
	err = db.InTenant(ctx, appPool, f.dispatcher, func(tx pgx.Tx) error {
		var e error
		o, e = orders.Create(ctx, tx, f.ownerID, orders.CreateInput{
			CustomerID: f.customer.ID, AddressID: a.ID, PaymentMethod: "cash",
			Items: []orders.Item{{Description: "Pizza", Quantity: 1, UnitPriceCents: 3000}},
		})
		return e
	})
	if err != nil {
		t.Fatal(err)
	}
	if o.Address.Source != "lai" || *o.Address.Lat != avenueLat || *o.Address.Lng != avenueLng {
		t.Fatalf("snapshot do pedido sem proveniência ou com eixo trocado: %+v", o.Address)
	}
}
