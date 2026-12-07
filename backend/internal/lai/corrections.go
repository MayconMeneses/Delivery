package lai

import (
	"context"
	"strings"
	"time"

	"github.com/delivery/backend/internal/audit"
	"github.com/delivery/backend/internal/platform/apperr"
	"github.com/jackc/pgx/v5"
)

// CorrectionInput registra "este texto fica neste ponto" para o estabelecimento.
type CorrectionInput struct {
	Text       string  `json:"text"`
	StreetID   string  `json:"street_id"`
	LocalityID string  `json:"locality_id"`
	Lat        float64 `json:"lat"`
	Lng        float64 `json:"lng"`
	Note       string  `json:"note"`
}

type Correction struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	Text       string    `json:"text"`
	StreetID   *string   `json:"street_id"`
	LocalityID *string   `json:"locality_id"`
	Lat        float64   `json:"lat"`
	Lng        float64   `json:"lng"`
	Note       string    `json:"note"`
	CreatedAt  time.Time `json:"created_at"`
}

// AddCorrection grava uma correção PRIVADA do tenant corrente. Ela nunca vai para a
// base global por este caminho (seção 13: revisão humana não autoriza promoção).
func AddCorrection(ctx context.Context, tx pgx.Tx, actor string, in CorrectionInput) (Correction, error) {
	in.Text = strings.Join(strings.Fields(in.Text), " ")
	in.Note = strings.TrimSpace(in.Note)
	switch {
	case len([]rune(in.Text)) < 3 || len([]rune(in.Text)) > 200:
		return Correction{}, apperr.New(apperr.ErrInvalid, "descrição deve ter de 3 a 200 caracteres")
	case len([]rune(in.Note)) > 500:
		return Correction{}, apperr.New(apperr.ErrInvalid, "observação deve ter até 500 caracteres")
	case (in.StreetID == "") == (in.LocalityID == ""):
		return Correction{}, apperr.New(apperr.ErrInvalid, "informe a rua ou a localidade (só uma)")
	case in.Lat < -90 || in.Lat > 90 || in.Lng < -180 || in.Lng > 180:
		return Correction{}, apperr.New(apperr.ErrInvalid, "coordenadas fora do intervalo válido")
	}
	if in.LocalityID != "" {
		var kind string
		err := tx.QueryRow(ctx, `SELECT kind FROM app.lai_localities WHERE id = $1`, in.LocalityID).Scan(&kind)
		if err != nil {
			return Correction{}, apperr.FromDB(err)
		}
		if kind == "city" || kind == "state" {
			return Correction{}, apperr.New(apperr.ErrInvalid, "escolha um bairro ou localidade, não a cidade inteira")
		}
	} else {
		var ok bool
		if err := tx.QueryRow(ctx, `SELECT true FROM app.lai_streets WHERE id = $1`, in.StreetID).Scan(&ok); err != nil {
			return Correction{}, apperr.FromDB(err)
		}
	}
	var c Correction
	err := tx.QueryRow(ctx, `
		INSERT INTO app.lai_corrections (text, street_id, locality_id, location, note, created_by)
		VALUES ($1, nullif($2, '')::uuid, nullif($3, '')::uuid,
		        public.ST_SetSRID(public.ST_MakePoint($5::float8, $4::float8), 4326)::public.geography, $6, $7)
		RETURNING id, kind, text, street_id::text, locality_id::text,
		          public.ST_Y(location::public.geometry), public.ST_X(location::public.geometry), note, created_at`,
		in.Text, in.StreetID, in.LocalityID, in.Lat, in.Lng, in.Note, actor).
		Scan(&c.ID, &c.Kind, &c.Text, &c.StreetID, &c.LocalityID, &c.Lat, &c.Lng, &c.Note, &c.CreatedAt)
	if err != nil {
		return Correction{}, apperr.FromDB(err)
	}
	return c, audit.Record(ctx, tx, actor, "lai.correction_created", "lai_correction", c.ID, nil, c)
}

// ResolveRef confere uma referência escolhida pela pessoa e devolve a precisão do ponto.
// "correction:<id>" só resolve para correções do tenant corrente (RLS).
func ResolveRef(ctx context.Context, tx pgx.Tx, source, ref string) (precision string, err error) {
	kind, id, ok := strings.Cut(ref, ":")
	if !ok || id == "" {
		return "", apperr.New(apperr.ErrInvalid, "referência da sugestão inválida")
	}
	var q string
	switch {
	case source == "lai" && kind == "street":
		q, precision = `SELECT true FROM app.lai_streets WHERE id = $1`, PrecisionStreet
	case source == "lai" && kind == "locality":
		q, precision = `SELECT true FROM app.lai_localities WHERE id = $1`, PrecisionLocality
	case source == "correction" && kind == "correction":
		q, precision = `SELECT true FROM app.lai_corrections WHERE id = $1 AND retired_at IS NULL`, PrecisionPoint
	default:
		return "", apperr.New(apperr.ErrInvalid, "referência não corresponde à origem informada")
	}
	var found bool
	if err := tx.QueryRow(ctx, q, id).Scan(&found); err != nil {
		if apperr.IsNotFound(apperr.FromDB(err)) {
			return "", apperr.New(apperr.ErrInvalid, "sugestão escolhida não existe mais; busque de novo")
		}
		return "", apperr.FromDB(err)
	}
	return precision, nil
}
