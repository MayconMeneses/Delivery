package lai

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/platform/apperr"
)

// Dados oficiais versionados no repositório (fonte, licença e data dentro de cada arquivo).
// Só nomes: a API de Localidades do IBGE não traz coordenadas, e nenhuma é inventada.
//
//go:embed data/*.json
var officialData embed.FS

// IBGEMunicipality é o formato de data/ibge-<código>-*.json.
type IBGEMunicipality struct {
	Source       string `json:"source"`
	License      string `json:"license"`
	RetrievedAt  string `json:"retrieved_at"`
	State        string `json:"state"`
	Municipality struct {
		IBGEID string `json:"ibge_id"`
		Name   string `json:"name"`
	} `json:"municipality"`
	Districts []struct {
		IBGEID string `json:"ibge_id"`
		Name   string `json:"name"`
	} `json:"districts"`
}

// OfficialMunicipalities devolve os municípios oficiais embutidos no binário.
func OfficialMunicipalities() ([]IBGEMunicipality, error) {
	entries, err := officialData.ReadDir("data")
	if err != nil {
		return nil, err
	}
	var out []IBGEMunicipality
	for _, e := range entries {
		raw, err := officialData.ReadFile("data/" + e.Name())
		if err != nil {
			return nil, err
		}
		var m IBGEMunicipality
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		if m.Municipality.IBGEID == "" || m.Municipality.Name == "" || m.State == "" || m.License == "" || len(m.Districts) == 0 {
			return nil, fmt.Errorf("%s: arquivo incompleto", e.Name())
		}
		out = append(out, m)
	}
	return out, nil
}

// LoadIBGE carrega município e distritos na base global. Idempotente: se o município
// já foi carregado (source_ref ibge:<código>), não faz nada. Exige BeginLoad antes.
func LoadIBGE(ctx context.Context, tx pgx.Tx, m IBGEMunicipality) (created bool, err error) {
	ref := "ibge:" + m.Municipality.IBGEID
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM app.lai_localities WHERE source = 'import' AND source_ref = $1)`,
		ref).Scan(&exists); err != nil {
		return false, apperr.FromDB(err)
	}
	if exists {
		return false, nil
	}
	o := Origin{Source: "import", Ref: ref, License: m.License + " — " + m.Source + ", obtido em " + m.RetrievedAt}
	cityID, err := InsertLocality(ctx, tx, o, "city", m.Municipality.Name, "", strings.ToUpper(m.State), nil, nil)
	if err != nil {
		return false, err
	}
	for _, d := range m.Districts {
		do := o
		do.Ref = "ibge:" + d.IBGEID
		if _, err := InsertLocality(ctx, tx, do, "district", d.Name, cityID, "", nil, nil); err != nil {
			return false, err
		}
	}
	return true, nil
}
