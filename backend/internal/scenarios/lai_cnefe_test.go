package scenarios

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/lai"
)

// Ruas e localidades de Croatá-CE (CNEFE 2022, agregado): carga idempotente e busca.
func TestLAICNEFECroataStreets(t *testing.T) {
	ctx := context.Background()
	ms, err := lai.OfficialMunicipalities()
	if err != nil {
		t.Fatal(err)
	}
	cs, err := lai.CNEFEMunicipalities()
	if err != nil || len(cs) != 1 {
		t.Fatalf("dados do CNEFE: %v (%d)", err, len(cs))
	}
	for _, s := range cs[0].Streets {
		if strings.Contains(strings.ToLower(s.Name), "denominacao") || (s.Locality == "") == (s.District == "") {
			t.Errorf("rua inválida: %+v", s)
		}
		// Só entra coordenada dentro da região de Croatá (troca de lat/lng falha aqui).
		if s.Lat != nil && (*s.Lat < -4.8 || *s.Lat > -4.1 || *s.Lng < -41.3 || *s.Lng > -40.6) {
			t.Errorf("coordenada fora de Croatá: %+v", s)
		}
	}

	conn, err := pgx.Connect(ctx, env("DELIVERY_MIGRATOR_DSN", "postgres://delivery_migrator:dev_migrator_pw@localhost:5433/delivery_test?sslmode=disable"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	for round := 0; round < 2; round++ {
		var created bool
		err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			if err := lai.BeginLoad(ctx, tx); err != nil {
				return err
			}
			for _, m := range ms {
				if _, err := lai.LoadIBGE(ctx, tx, m); err != nil {
					return err
				}
			}
			var e error
			created, e = lai.LoadCNEFE(ctx, tx, cs[0])
			return e
		})
		if err != nil {
			t.Fatalf("carga %d: %v", round, err)
		}
		if round == 1 && created {
			t.Error("a segunda carga não pode criar nada")
		}
	}
	var cityID string
	var streets int
	if err := appPool.QueryRow(ctx, `SELECT c.id, (SELECT count(*) FROM app.lai_streets s WHERE s.city_id = c.id AND s.source_ref = 'cnefe2022:2304236')
		FROM app.lai_localities c WHERE c.source_ref = 'ibge:2304236' AND c.kind = 'city'`).Scan(&cityID, &streets); err != nil {
		t.Fatal(err)
	}
	if streets != len(cs[0].Streets) {
		t.Errorf("ruas no banco %d, no arquivo %d", streets, len(cs[0].Streets))
	}

	f := newFixture(t, "cnefe")
	for query, want := range map[string][2]string{ // consulta: rua, bairro
		"r manoel braga 120":      {"Rua Manoel Braga", "Centro"},
		"coronel raimundo melo":   {"Rua Coronel Raimundo de Melo", "Centro"},
		"av joaquin sotero":       {"Avenida Joaquim Sotero", "Barra do Sotero"},
		"travessa cazuza pinho":   {"Travessa Cazuza de Pinho", "Centro"},
		"sagrado coração jesus":   {"Rua Sagrado Coração de Jesus", "Santa Tereza"},
		"sitio andrade":           {"", "Sítio Andrade"},
		"volta do rio":            {"", "Volta do Rio"},
		"rua francisco cafage 10": {"Rua Francisco Cafaje", "Betânia"},
	} {
		s, _ := search(t, f, query, cityID)
		ok := false
		for _, x := range s {
			if x.Street == want[0] && x.District == want[1] {
				ok = x.City == "Croatá" && x.State == "CE"
			}
		}
		if !ok {
			t.Errorf("%q não achou %v: %+v", query, want, s)
		}
	}
}
