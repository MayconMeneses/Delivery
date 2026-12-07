package scenarios

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/lai"
)

// Base oficial de Croatá-CE (D-02): município e 8 distritos do IBGE, sem coordenadas.
func TestLAIOfficialCroataDistricts(t *testing.T) {
	ms, err := lai.OfficialMunicipalities()
	if err != nil {
		t.Fatalf("ler dados oficiais: %v", err)
	}
	var croata *lai.IBGEMunicipality
	for i := range ms {
		if ms[i].Municipality.IBGEID == "2304236" {
			croata = &ms[i]
		}
	}
	if croata == nil || croata.State != "CE" || len(croata.Districts) != 8 {
		t.Fatalf("dados de Croatá ausentes ou incompletos: %+v", croata)
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, env("DELIVERY_MIGRATOR_DSN", "postgres://delivery_migrator:dev_migrator_pw@localhost:5433/delivery_test?sslmode=disable"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	for round := 0; round < 2; round++ { // a segunda carga não pode duplicar
		err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			if err := lai.BeginLoad(ctx, tx); err != nil {
				return err
			}
			_, e := lai.LoadIBGE(ctx, tx, *croata)
			return e
		})
		if err != nil {
			t.Fatalf("carga %d: %v", round, err)
		}
	}
	var cityID string
	var districts int
	if err := appPool.QueryRow(ctx, `
		SELECT c.id, (SELECT count(*) FROM app.lai_localities d WHERE d.parent_id = c.id AND d.kind = 'district')
		  FROM app.lai_localities c WHERE c.source = 'import' AND c.source_ref = 'ibge:2304236'`).Scan(&cityID, &districts); err != nil {
		t.Fatalf("município carregado não encontrado (ou duplicado): %v", err)
	}
	if districts != 8 {
		t.Fatalf("esperava 8 distritos, achou %d", districts)
	}

	f := newFixture(t, "croata")
	for query, want := range map[string]string{
		"barra do sotero": "Barra do Sotero",
		"santa teresa":    "Santa Tereza", // grafia oficial com z
		"sao roque":       "São Roque",
		"reparticao":      "Repartição",
		"lagoa da cruz":   "Lagoa da Cruz",
		// texto com palavras a mais, como a pessoa costuma digitar
		"betania croata":         "Betânia",
		"sitio em vista alegre":  "Vista Alegre",
		"rua 2, barra do sotero": "Barra do Sotero",
	} {
		s, _ := search(t, f, query, cityID)
		var hit *lai.Suggestion
		for i := range s {
			if s[i].Kind == "locality" && s[i].District == want {
				hit = &s[i]
			}
		}
		if hit == nil {
			t.Errorf("%q não encontrou o distrito %q: %+v", query, want, s)
			continue
		}
		if hit.City != "Croatá" || hit.State != "CE" || hit.Lat != nil || hit.Lng != nil {
			t.Errorf("%q: cidade/UF errada ou coordenada inventada: %+v", query, hit)
		}
	}
}
