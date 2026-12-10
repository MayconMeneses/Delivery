package lai

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/platform/apperr"
)

// Ruas e localidades do CNEFE (Censo 2022, IBGE), já AGREGADAS por cmd/build-cnefe:
// nenhum endereço individual fica no repositório nem na base.
//
//go:embed data/cnefe/*.json
var cnefeData embed.FS

// CNEFELocality é bairro, comunidade ou localidade rural sob o município.
type CNEFELocality struct {
	Name string   `json:"name"`
	Kind string   `json:"kind"` // community | rural_locality
	Lat  *float64 `json:"lat,omitempty"`
	Lng  *float64 `json:"lng,omitempty"`
}

// CNEFEStreet é um logradouro num bairro/localidade. Lat/Lng, se houver, é só
// um ponto representativo (precisão de rua).
type CNEFEStreet struct {
	Name       string   `json:"name"`
	PostalCode string   `json:"postal_code"`
	District   string   `json:"district,omitempty"` // código IBGE do distrito, ou
	Locality   string   `json:"locality,omitempty"` // nome em CNEFEMunicipality.Localities
	Lat        *float64 `json:"lat,omitempty"`
	Lng        *float64 `json:"lng,omitempty"`
}

// CNEFEMunicipality é o formato de data/cnefe/<código>.json.
type CNEFEMunicipality struct {
	Source      string          `json:"source"`
	License     string          `json:"license"`
	RetrievedAt string          `json:"retrieved_at"`
	IBGEID      string          `json:"ibge_id"`
	Localities  []CNEFELocality `json:"localities"`
	Streets     []CNEFEStreet   `json:"streets"`
}

// CNEFEMunicipalities devolve os municípios embutidos no binário.
func CNEFEMunicipalities() ([]CNEFEMunicipality, error) {
	entries, err := cnefeData.ReadDir("data/cnefe")
	if err != nil {
		return nil, err
	}
	var out []CNEFEMunicipality
	for _, e := range entries {
		raw, err := cnefeData.ReadFile("data/cnefe/" + e.Name())
		if err != nil {
			return nil, err
		}
		var m CNEFEMunicipality
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		if m.IBGEID == "" || m.License == "" || len(m.Streets) == 0 {
			return nil, fmt.Errorf("%s: arquivo incompleto", e.Name())
		}
		out = append(out, m)
	}
	return out, nil
}

// LoadCNEFE carrega ruas e localidades. Exige BeginLoad e LoadIBGE antes. Idempotente:
// se o município já tem ruas desta carga, não faz nada.
func LoadCNEFE(ctx context.Context, tx pgx.Tx, m CNEFEMunicipality) (created bool, err error) {
	ref := "cnefe2022:" + m.IBGEID
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM app.lai_streets WHERE source = 'import' AND source_ref = $1)`,
		ref).Scan(&exists); err != nil {
		return false, apperr.FromDB(err)
	}
	if exists {
		return false, nil
	}
	var cityID string
	err = tx.QueryRow(ctx, `SELECT id FROM app.lai_localities WHERE source = 'import' AND kind = 'city' AND source_ref = $1`,
		"ibge:"+m.IBGEID).Scan(&cityID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, fmt.Errorf("município %s ainda não carregado", m.IBGEID)
	} else if err != nil {
		return false, apperr.FromDB(err)
	}
	o := Origin{Source: "import", Ref: ref, License: m.License + " — " + m.Source + ", obtido em " + m.RetrievedAt}
	places := map[string]string{}
	rows, err := tx.Query(ctx, `SELECT source_ref, id FROM app.lai_localities WHERE parent_id = $1 AND kind = 'district' AND source = 'import'`, cityID)
	if err != nil {
		return false, apperr.FromDB(err)
	}
	var dref, did string
	if _, err := pgx.ForEachRow(rows, []any{&dref, &did}, func() error { places[dref] = did; return nil }); err != nil {
		return false, apperr.FromDB(err)
	}
	for _, l := range m.Localities {
		id, err := InsertLocality(ctx, tx, o, l.Kind, l.Name, cityID, "", l.Lat, l.Lng)
		if err != nil {
			return false, err
		}
		places[l.Name] = id
	}
	for _, s := range m.Streets {
		key := s.Locality
		if s.District != "" {
			key = "ibge:" + s.District
		}
		placeID, ok := places[key]
		if !ok {
			return false, fmt.Errorf("rua %q: bairro %q desconhecido", s.Name, key)
		}
		if _, err := InsertStreet(ctx, tx, o, cityID, placeID, s.Name, s.PostalCode, s.Lat, s.Lng); err != nil {
			return false, err
		}
	}
	return true, nil
}
