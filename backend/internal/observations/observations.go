// Package observations guarda o ponto que o entregador registra na porta do cliente
// (seção 13: sugestão de entregador) e a revisão humana que o transforma, ou não,
// na localização do endereço.
//
// Não é rastreamento: um ponto por entrega, tirado só quando o entregador toca no botão.
// Ficar sem GPS (recusa, tempo esgotado) nunca impede concluir a entrega: é outro comando.
package observations

import (
	"context"
	"math"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/audit"
	"github.com/delivery/backend/internal/customers"
	"github.com/delivery/backend/internal/platform/apperr"
)

// MaxAccuracyM: acima disso o ponto não ajuda a achar a porta (mesmo limite do banco).
const MaxAccuracyM = 1000

// LateWindow permite registrar logo depois de concluir (a tarefa some da lista ao concluir).
const LateWindow = 30 * time.Minute

type Observation struct {
	ID         string     `json:"id"`
	AddressID  string     `json:"address_id"`
	DeliveryID string     `json:"delivery_id"`
	Lat        float64    `json:"lat"`
	Lng        float64    `json:"lng"`
	AccuracyM  float32    `json:"accuracy_m"`
	ObservedAt time.Time  `json:"observed_at"`
	Status     string     `json:"status"`
	ReviewedAt *time.Time `json:"reviewed_at"`
	ReviewNote string     `json:"review_note"`
	Version    int32      `json:"version"`
}

const cols = `id, address_id, delivery_id, public.ST_Y(location::public.geometry), public.ST_X(location::public.geometry),
	accuracy_m, observed_at, status, reviewed_at, review_note, version`

func scan(row pgx.Row) (Observation, error) {
	var o Observation
	err := row.Scan(&o.ID, &o.AddressID, &o.DeliveryID, &o.Lat, &o.Lng, &o.AccuracyM, &o.ObservedAt,
		&o.Status, &o.ReviewedAt, &o.ReviewNote, &o.Version)
	return o, apperr.FromDB(err)
}

// Input é o que o celular do entregador envia.
type Input struct {
	Lat       float64 `json:"lat"`
	Lng       float64 `json:"lng"`
	AccuracyM float64 `json:"accuracy_m"`
}

func (in Input) validate() error {
	switch {
	case math.IsNaN(in.Lat) || math.IsNaN(in.Lng) || in.Lat < -90 || in.Lat > 90 || in.Lng < -180 || in.Lng > 180:
		return apperr.New(apperr.ErrInvalid, "coordenadas fora do intervalo válido")
	case !(in.AccuracyM > 0):
		return apperr.New(apperr.ErrInvalid, "precisão do GPS ausente")
	case in.AccuracyM > MaxAccuracyM:
		return apperr.New(apperr.ErrInvalid, "GPS impreciso demais (mais de %d m); tente ao ar livre", MaxAccuracyM)
	}
	return nil
}

// Record grava o ponto de uma entrega DO PRÓPRIO entregador (userID). Entrega de outro
// entregador ou de outro tenant aparece como inexistente.
func Record(ctx context.Context, tx pgx.Tx, userID, deliveryID string, in Input) (Observation, error) {
	if err := in.validate(); err != nil {
		return Observation{}, err
	}
	var status, addressID string
	var finished *time.Time
	err := tx.QueryRow(ctx, `
		SELECT d.status, d.finished_at, o.addr_source_id
		  FROM app.deliveries d
		  JOIN app.orders o ON o.id = d.order_id
		  JOIN app.couriers c ON c.id = d.courier_id
		 WHERE d.id = $1 AND c.user_id = $2`, deliveryID, userID).Scan(&status, &finished, &addressID)
	if err != nil {
		return Observation{}, apperr.FromDB(err)
	}
	inWindow := status == "in_transit" ||
		(status == "delivered" && finished != nil && time.Since(*finished) <= LateWindow)
	if !inWindow {
		return Observation{}, apperr.New(apperr.ErrConflict, "só dá para registrar o ponto em rota ou logo após entregar")
	}
	o, err := scan(tx.QueryRow(ctx, `
		INSERT INTO app.address_observations (address_id, delivery_id, observed_by, location, accuracy_m)
		VALUES ($1, $2, $3, public.ST_SetSRID(public.ST_MakePoint($5::float8, $4::float8), 4326)::public.geography, $6)
		RETURNING `+cols, addressID, deliveryID, userID, in.Lat, in.Lng, in.AccuracyM))
	if err != nil {
		return Observation{}, err // unique (tenant, entrega) vira 409: um ponto por entrega
	}
	return o, audit.Record(ctx, tx, userID, "address_observation.recorded", "address_observation", o.ID, nil, o)
}

// Pending é um ponto aguardando revisão, com o que a pessoa precisa para decidir sem mapa.
type Pending struct {
	Observation
	CustomerName string   `json:"customer_name"`
	Street       string   `json:"street"`
	Number       string   `json:"number"`
	District     string   `json:"district"`
	City         string   `json:"city"`
	Reference    string   `json:"reference"`
	CurrentLat   *float64 `json:"current_lat"`
	CurrentLng   *float64 `json:"current_lng"`
	// DistanceM: distância (geodésica) até o ponto atual do endereço, se houver.
	DistanceM *float64 `json:"distance_m"`
}

func ListPending(ctx context.Context, tx pgx.Tx, limit int) ([]Pending, error) {
	rows, err := tx.Query(ctx, `
		SELECT o.id, o.address_id, o.delivery_id, public.ST_Y(o.location::public.geometry), public.ST_X(o.location::public.geometry),
		       o.accuracy_m, o.observed_at, o.status, o.reviewed_at, o.review_note, o.version,
		       c.name, a.street, a.number, a.district, a.city, a.reference,
		       CASE WHEN a.location IS NULL THEN NULL ELSE public.ST_Y(a.location::public.geometry) END,
		       CASE WHEN a.location IS NULL THEN NULL ELSE public.ST_X(a.location::public.geometry) END,
		       CASE WHEN a.location IS NULL THEN NULL ELSE public.ST_Distance(o.location, a.location) END
		  FROM app.address_observations o
		  JOIN app.customer_addresses a ON a.id = o.address_id
		  JOIN app.customers c ON c.id = a.customer_id
		 WHERE o.status = 'pending' AND a.archived_at IS NULL
		 ORDER BY o.observed_at
		 LIMIT $1`, limit)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	defer rows.Close()
	out := []Pending{}
	for rows.Next() {
		var p Pending
		if err := rows.Scan(&p.ID, &p.AddressID, &p.DeliveryID, &p.Lat, &p.Lng, &p.AccuracyM, &p.ObservedAt, &p.Status,
			&p.ReviewedAt, &p.ReviewNote, &p.Version, &p.CustomerName, &p.Street, &p.Number, &p.District, &p.City,
			&p.Reference, &p.CurrentLat, &p.CurrentLng, &p.DistanceM); err != nil {
			return nil, apperr.FromDB(err)
		}
		out = append(out, p)
	}
	return out, apperr.FromDB(rows.Err())
}

// ReviewInput: decisão humana sobre um ponto.
type ReviewInput struct {
	Decision        string `json:"decision"` // accept | reject
	Note            string `json:"note"`
	ExpectedVersion int32  `json:"expected_version"`
}

type ReviewResult struct {
	Observation Observation        `json:"observation"`
	Address     *customers.Address `json:"address"`
}

// Review aceita (o ponto vira a localização do endereço) ou recusa. Ordem de travas:
// observação, depois endereço.
func Review(ctx context.Context, tx pgx.Tx, actor, id string, in ReviewInput) (ReviewResult, error) {
	in.Note = strings.TrimSpace(in.Note)
	if in.Decision != "accept" && in.Decision != "reject" {
		return ReviewResult{}, apperr.New(apperr.ErrInvalid, "decisão deve ser accept ou reject")
	}
	if len([]rune(in.Note)) > 500 {
		return ReviewResult{}, apperr.New(apperr.ErrInvalid, "observação deve ter até 500 caracteres")
	}
	before, err := scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM app.address_observations WHERE id = $1 FOR UPDATE`, id))
	if err != nil {
		return ReviewResult{}, err
	}
	if before.Version != in.ExpectedVersion {
		return ReviewResult{}, apperr.New(apperr.ErrConflict, "ponto foi alterado por outra pessoa (versão %d)", before.Version)
	}
	if before.Status != "pending" {
		return ReviewResult{}, apperr.New(apperr.ErrConflict, "ponto já foi revisado")
	}
	// Erro observado: medido antes de aceitar, porque aceitar sobrescreve a localização.
	// Trava o endereço aqui (ordem: observação, depois endereço).
	var prevDistance *float64
	if err := tx.QueryRow(ctx, `
		SELECT public.ST_Distance(a.location, o.location)
		  FROM app.customer_addresses a, app.address_observations o
		 WHERE a.id = $1 AND o.id = $2
		   FOR UPDATE OF a`, before.AddressID, id).Scan(&prevDistance); err != nil {
		return ReviewResult{}, apperr.FromDB(err)
	}
	var res ReviewResult
	status := "rejected"
	if in.Decision == "accept" {
		status = "accepted"
		a, err := customers.SetObservedLocation(ctx, tx, actor, before.AddressID, before.Lat, before.Lng, before.AccuracyM)
		if err != nil {
			return ReviewResult{}, err
		}
		res.Address = &a
	}
	res.Observation, err = scan(tx.QueryRow(ctx, `
		UPDATE app.address_observations
		   SET status = $2, reviewed_by = $3, reviewed_at = now(), review_note = $4,
		       prev_distance_m = $5, version = version + 1
		 WHERE id = $1
		RETURNING `+cols, id, status, actor, in.Note, prevDistance))
	if err != nil {
		return ReviewResult{}, err
	}
	return res, audit.Record(ctx, tx, actor, "address_observation."+status, "address_observation", id, before, res.Observation)
}
