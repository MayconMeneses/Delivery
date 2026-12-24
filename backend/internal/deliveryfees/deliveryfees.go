// Package deliveryfees mantém a tabela de taxas de entrega por bairro ou localidade (D-13).
// O sistema só sugere; vale o valor gravado no pedido.
package deliveryfees

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/audit"
	"github.com/delivery/backend/internal/platform/apperr"
)

// MaxFeeCents é o teto da taxa (R$ 1.000,00): acima disso é quase certo que foi erro de digitação.
const MaxFeeCents = 100_000

// Match liga a taxa (f) ao endereço do cliente (a). Usado também por orders.Create.
const Match = `f.place_norm = app.lai_norm(a.district) AND f.city_norm = app.lai_norm(a.city)`

// Fee é o preço de um lugar.
type Fee struct {
	ID       string `json:"id"`
	Place    string `json:"place"`
	City     string `json:"city"`
	FeeCents int64  `json:"fee_cents"`
	Version  int32  `json:"version"`
}

// Unpriced é um bairro que já aparece em endereços de clientes e ainda não tem preço.
type Unpriced struct {
	Place     string `json:"place"`
	City      string `json:"city"`
	Addresses int    `json:"addresses"`
}

// Table é a tabela da loja e o que falta nela.
type Table struct {
	Fees     []Fee      `json:"fees"`
	Unpriced []Unpriced `json:"unpriced"`
}

const cols = `id, place, city, fee_cents, version`

func scan(row pgx.Row) (Fee, error) {
	var f Fee
	err := row.Scan(&f.ID, &f.Place, &f.City, &f.FeeCents, &f.Version)
	return f, apperr.FromDB(err)
}

func validFee(cents int64) error {
	if cents < 0 || cents > MaxFeeCents {
		return apperr.New(apperr.ErrInvalid, "a taxa deve ficar entre R$ 0,00 e R$ 1.000,00")
	}
	return nil
}

// List devolve a tabela, por cidade e lugar, e até 50 bairros de clientes ainda sem preço.
func List(ctx context.Context, tx pgx.Tx) (Table, error) {
	t := Table{Fees: []Fee{}, Unpriced: []Unpriced{}}
	rows, err := tx.Query(ctx, `SELECT `+cols+` FROM app.delivery_fees ORDER BY city_norm, place_norm`)
	if err != nil {
		return t, apperr.FromDB(err)
	}
	if t.Fees, err = pgx.AppendRows(t.Fees, rows, func(r pgx.CollectableRow) (Fee, error) { return scan(r) }); err != nil {
		return t, apperr.FromDB(err)
	}
	rows, err = tx.Query(ctx, `
		WITH written AS MATERIALIZED ( -- a normalização é cara: uma vez por grafia, não por endereço
		  SELECT btrim(district) AS district, btrim(city) AS city, count(*) AS n
		    FROM app.customer_addresses WHERE archived_at IS NULL AND btrim(district) <> '' GROUP BY 1, 2
		), a AS MATERIALIZED (
		  SELECT *, app.lai_norm(district) AS place_norm, app.lai_norm(city) AS city_norm FROM written
		)
		SELECT min(district), min(city), sum(n)::int FROM a
		 WHERE place_norm <> '' AND city_norm <> '' AND NOT EXISTS (
		       SELECT 1 FROM app.delivery_fees f WHERE f.place_norm = a.place_norm AND f.city_norm = a.city_norm)
		 GROUP BY city_norm, place_norm
		 ORDER BY sum(n) DESC, 2, 1 LIMIT 50`)
	if err != nil {
		return t, apperr.FromDB(err)
	}
	t.Unpriced, err = pgx.AppendRows(t.Unpriced, rows, pgx.RowToStructByPos[Unpriced])
	return t, apperr.FromDB(err)
}

// Create põe preço num lugar. Lugar repetido na mesma cidade é conflito.
func Create(ctx context.Context, tx pgx.Tx, actor, place, city string, cents int64) (Fee, error) {
	place, city = strings.TrimSpace(place), strings.TrimSpace(city)
	if place == "" || city == "" || utf8.RuneCountInString(place) > 80 || utf8.RuneCountInString(city) > 80 {
		return Fee{}, apperr.New(apperr.ErrInvalid, "informe o bairro ou localidade e a cidade (até 80 letras)")
	}
	if err := validFee(cents); err != nil {
		return Fee{}, err
	}
	var valid bool
	if err := tx.QueryRow(ctx, `SELECT app.lai_norm($1) <> '' AND app.lai_norm($2) <> ''`, place, city).Scan(&valid); err != nil {
		return Fee{}, apperr.FromDB(err)
	}
	if !valid {
		return Fee{}, apperr.New(apperr.ErrInvalid, "o nome do lugar e o da cidade precisam ter letras ou números")
	}
	f, err := scan(tx.QueryRow(ctx, `
		INSERT INTO app.delivery_fees (place, city, fee_cents) VALUES ($1, $2, $3)
		ON CONFLICT (tenant_id, city_norm, place_norm) DO NOTHING RETURNING `+cols, place, city, cents))
	if apperr.IsNotFound(err) {
		return Fee{}, apperr.New(apperr.ErrConflict, "%s (%s) já tem preço: mude o valor na tabela", place, city)
	}
	if err != nil {
		return Fee{}, err
	}
	return f, audit.Record(ctx, tx, actor, "delivery_fee.created", "delivery_fee", f.ID, nil, f)
}

// lock busca a linha para mudar e confere se ninguém mudou antes.
func lock(ctx context.Context, tx pgx.Tx, id string, version int32) (Fee, error) {
	f, err := scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM app.delivery_fees WHERE id = $1 FOR UPDATE`, id))
	if err != nil {
		return Fee{}, err
	}
	if f.Version != version {
		return Fee{}, apperr.New(apperr.ErrConflict, "o preço deste lugar mudou; confira o valor atual")
	}
	return f, nil
}

// SetFee troca o preço. Pedidos já feitos não mudam.
func SetFee(ctx context.Context, tx pgx.Tx, actor, id string, cents int64, version int32) (Fee, error) {
	if err := validFee(cents); err != nil {
		return Fee{}, err
	}
	before, err := lock(ctx, tx, id, version)
	if err != nil {
		return Fee{}, err
	}
	f, err := scan(tx.QueryRow(ctx, `
		UPDATE app.delivery_fees SET fee_cents = $2, version = version + 1, updated_at = now()
		 WHERE id = $1 RETURNING `+cols, id, cents))
	if err != nil {
		return Fee{}, err
	}
	return f, audit.Record(ctx, tx, actor, "delivery_fee.changed", "delivery_fee", id, before, f)
}

// Remove tira o lugar da tabela; ele volta a ficar sem sugestão.
func Remove(ctx context.Context, tx pgx.Tx, actor, id string, version int32) (Fee, error) {
	f, err := lock(ctx, tx, id, version)
	if err != nil {
		return Fee{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM app.delivery_fees WHERE id = $1`, id); err != nil {
		return Fee{}, apperr.FromDB(err)
	}
	return f, audit.Record(ctx, tx, actor, "delivery_fee.removed", "delivery_fee", id, f, nil)
}

// ForAddress devolve a taxa sugerida para o endereço; nil quando o lugar não tem preço.
func ForAddress(ctx context.Context, tx pgx.Tx, addressID string) (*Fee, error) {
	var id, place, city *string
	var cents *int64
	var version *int32
	err := tx.QueryRow(ctx, `
		SELECT f.id, f.place, f.city, f.fee_cents, f.version
		  FROM app.customer_addresses a LEFT JOIN app.delivery_fees f ON `+Match+`
		 WHERE a.id = $1 AND a.archived_at IS NULL`, addressID).Scan(&id, &place, &city, &cents, &version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.New(apperr.ErrNotFound, "endereço não encontrado")
	}
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	if id == nil {
		return nil, nil
	}
	return &Fee{ID: *id, Place: *place, City: *city, FeeCents: *cents, Version: *version}, nil
}
