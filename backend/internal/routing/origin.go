package routing

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/audit"
	"github.com/delivery/backend/internal/platform/apperr"
)

// Origin é o ponto de saída do estabelecimento, marcado e confirmado por uma pessoa.
type Origin struct {
	Lat            float64 `json:"lat"`
	Lng            float64 `json:"lng"`
	ReturnToOrigin bool    `json:"return_to_origin"`
	Version        int32   `json:"version"`
}

type OriginInput struct {
	Lat             *float64 `json:"lat"`
	Lng             *float64 `json:"lng"`
	ReturnToOrigin  bool     `json:"return_to_origin"`
	ExpectedVersion int32    `json:"expected_version"` // 0 = ainda não existe
}

const originCols = `public.ST_Y(location::public.geometry), public.ST_X(location::public.geometry), return_to_origin, version`

const insertOrigin = `INSERT INTO app.establishment_locations (location, return_to_origin, updated_by)
	SELECT public.ST_SetSRID(public.ST_MakePoint($2::float8, $1::float8), 4326)::public.geography, $3::boolean, $4::uuid
	 WHERE $5::int = 0 RETURNING ` + originCols

const updateOrigin = `UPDATE app.establishment_locations
	SET location = public.ST_SetSRID(public.ST_MakePoint($2::float8, $1::float8), 4326)::public.geography,
	    return_to_origin = $3::boolean, updated_by = $4::uuid, updated_at = now(), version = version + 1
	WHERE version = $5::int RETURNING ` + originCols

func scanOrigin(row pgx.Row) (Origin, error) {
	var o Origin
	err := row.Scan(&o.Lat, &o.Lng, &o.ReturnToOrigin, &o.Version)
	return o, apperr.FromDB(err)
}

// GetOrigin devolve nil quando o estabelecimento ainda não marcou o ponto de saída.
func GetOrigin(ctx context.Context, tx pgx.Tx) (*Origin, error) {
	o, err := scanOrigin(tx.QueryRow(ctx, `SELECT `+originCols+` FROM app.establishment_locations`))
	if apperr.IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &o, nil
}

// SetOrigin cria ou troca o ponto de saída.
func SetOrigin(ctx context.Context, tx pgx.Tx, actor string, in OriginInput) (Origin, error) {
	if in.Lat == nil || in.Lng == nil || *in.Lat < -90 || *in.Lat > 90 || *in.Lng < -180 || *in.Lng > 180 ||
		(*in.Lat == 0 && *in.Lng == 0) {
		return Origin{}, apperr.New(apperr.ErrInvalid, "marque o ponto de saída no mapa")
	}
	before, err := GetOrigin(ctx, tx)
	if err != nil {
		return Origin{}, err
	}
	q := insertOrigin
	if in.ExpectedVersion != 0 {
		q = updateOrigin
	}
	o, err := scanOrigin(tx.QueryRow(ctx, q, *in.Lat, *in.Lng, in.ReturnToOrigin, actor, in.ExpectedVersion))
	if apperr.IsNotFound(err) {
		return Origin{}, apperr.New(apperr.ErrConflict, "o ponto de saída mudou; atualize a tela")
	}
	if err != nil {
		return Origin{}, err
	}
	return o, audit.Record(ctx, tx, actor, "establishment.location_set", "establishment", "", before, o)
}
