package lai

import (
	"context"

	"github.com/delivery/backend/internal/platform/apperr"
	"github.com/jackc/pgx/v5"
)

// Carga da base global. Só funciona numa transação do papel delivery_migrator
// (política lai_load); a aplicação (delivery_app) nunca escreve aqui.

// Origin registra proveniência e direito de uso de cada linha carregada.
type Origin struct {
	Source  string // internal_curated | fictitious_seed | import
	Ref     string
	License string
}

// BeginLoad marca a transação como carga autorizada da base (vale só nesta transação).
func BeginLoad(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, `SELECT set_config('app.lai_loader', 'on', true)`)
	return apperr.FromDB(err)
}

func pointExpr(lat, lng *float64) (any, any) {
	if lat == nil || lng == nil {
		return nil, nil
	}
	return *lat, *lng
}

// InsertLocality cria cidade, bairro, comunidade ou localidade rural.
func InsertLocality(ctx context.Context, tx pgx.Tx, o Origin, kind, name, parentID, state string, lat, lng *float64) (string, error) {
	la, ln := pointExpr(lat, lng)
	var id string
	err := tx.QueryRow(ctx, `
		INSERT INTO app.lai_localities (kind, name, parent_id, state_code, center, source, source_ref, license)
		VALUES ($1, $2, nullif($3, '')::uuid, $4,
		  CASE WHEN $5::float8 IS NULL THEN NULL
		       ELSE public.ST_SetSRID(public.ST_MakePoint($6::float8, $5::float8), 4326)::public.geography END,
		  $7, $8, $9)
		RETURNING id`, kind, name, parentID, state, la, ln, o.Source, o.Ref, o.License).Scan(&id)
	return id, apperr.FromDB(err)
}

// InsertStreet cria um logradouro. O centro, se houver, tem precisão de rua.
func InsertStreet(ctx context.Context, tx pgx.Tx, o Origin, cityID, districtID, name, postalCode string, lat, lng *float64) (string, error) {
	la, ln := pointExpr(lat, lng)
	var id string
	err := tx.QueryRow(ctx, `
		INSERT INTO app.lai_streets (city_id, district_id, name, postal_code, center, source, source_ref, license)
		VALUES ($1, nullif($2, '')::uuid, $3, $4,
		  CASE WHEN $5::float8 IS NULL THEN NULL
		       ELSE public.ST_SetSRID(public.ST_MakePoint($6::float8, $5::float8), 4326)::public.geography END,
		  $7, $8, $9)
		RETURNING id`, cityID, districtID, name, postalCode, la, ln, o.Source, o.Ref, o.License).Scan(&id)
	return id, apperr.FromDB(err)
}

// InsertAlias liga um nome alternativo a uma rua (streetID) ou localidade (localityID).
func InsertAlias(ctx context.Context, tx pgx.Tx, o Origin, streetID, localityID, alias, kind string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO app.lai_aliases (street_id, locality_id, alias, kind, source, license)
		VALUES (nullif($1, '')::uuid, nullif($2, '')::uuid, $3, $4, $5, $6)`,
		streetID, localityID, alias, kind, o.Source, o.License)
	return apperr.FromDB(err)
}
