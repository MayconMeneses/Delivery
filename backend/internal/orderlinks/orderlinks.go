// Package orderlinks cria, cancela e consulta o link de acompanhamento do cliente (D-12).
//
// Quem tem o link vê sem login; por isso a consulta devolve só o nome da loja, a situação do
// pedido e, durante a entrega, a posição do entregador. O código aparece uma única vez, na criação: o banco guarda só o hash.
package orderlinks

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/delivery/backend/internal/audit"
	"github.com/delivery/backend/internal/platform/apperr"
	"github.com/delivery/backend/internal/tracking"
)

const codeBytes = 24 // 192 bits

// Created é a resposta de quem gerou o link, já com o que o painel precisa para montar a mensagem.
type Created struct {
	Code          string    `json:"code"`
	ExpiresAt     time.Time `json:"expires_at"`
	StoreName     string    `json:"store_name"`
	CustomerPhone string    `json:"customer_phone"`
}

// View é tudo o que o cliente vê. Campo novo aqui fica público para quem tiver o link.
type View struct {
	StoreName string `json:"store_name"`
	Status    string `json:"status"`
	// Position: ausente = não há mapa agora (rastreamento desligado ou pedido fora da rua);
	// null = há mapa, mas a posição não pode ser mostrada neste momento (sem dizer por quê).
	Position json.RawMessage `json:"position,omitempty"`
}

// Position é a última posição do entregador, sem nome nem identificador.
type Position struct {
	Lat        float64 `json:"lat"`
	Lng        float64 `json:"lng"`
	AccuracyM  float64 `json:"accuracy_m"`
	AgeSeconds int64   `json:"age_seconds"` // calculada pelo servidor
	Fresh      bool    `json:"fresh"`
}

const (
	// Perto do endereço de outro cliente a posição é escondida: senão o link de um pedido
	// mostraria onde o outro mora.
	hideNearM = 200
	// Só localização confirmada serve de medida: a aproximada pode estar longe da porta de verdade.
	// Parada concluída sem localização confirmada: não dá para medir a distância, então espera.
	// (Se ela ainda não foi concluída, a posição fica escondida.)
	hideAfterStop = 5 * time.Minute
	// Paradas já concluídas que ainda contam como "da mesma saída".
	recentStops = 2 * time.Hour
)

var errNotFound = apperr.New(apperr.ErrNotFound, "link não encontrado")

func hashCode(code string) string {
	sum := sha256.Sum256([]byte(code))
	return hex.EncodeToString(sum[:])
}

func validCode(code string) bool {
	b, err := base64.RawURLEncoding.Strict().DecodeString(code)
	return err == nil && len(b) == codeBytes
}

// Create gera um link novo para um pedido em andamento. Links anteriores continuam valendo:
// o código deles não pode ser recuperado, e o cliente pode já ter recebido.
func Create(ctx context.Context, tx pgx.Tx, actor, orderID string) (Created, error) {
	var out Created
	var status string
	err := tx.QueryRow(ctx, `
		SELECT o.status, t.name, c.phone
		  FROM app.orders o
		  JOIN app.tenants t ON t.id = o.tenant_id
		  JOIN app.customers c ON c.tenant_id = o.tenant_id AND c.id = o.customer_id
		 WHERE o.id = $1`, orderID).Scan(&status, &out.StoreName, &out.CustomerPhone)
	if err != nil {
		return Created{}, apperr.FromDB(err)
	}
	if status == "delivered" || status == "cancelled" {
		return Created{}, apperr.New(apperr.ErrConflict, "o pedido já terminou; não há o que acompanhar")
	}
	b := make([]byte, codeBytes)
	if _, err := rand.Read(b); err != nil {
		return Created{}, err
	}
	out.Code = base64.RawURLEncoding.EncodeToString(b)
	var id string
	err = tx.QueryRow(ctx, `
		INSERT INTO app.order_links (order_id, code_hash, created_by) VALUES ($1, $2, $3)
		RETURNING id::text, expires_at`, orderID, hashCode(out.Code), actor).Scan(&id, &out.ExpiresAt)
	if err != nil {
		return Created{}, apperr.FromDB(err)
	}
	return out, audit.Record(ctx, tx, actor, "order_link.created", "order_link", id, nil, map[string]string{"order_id": orderID})
}

// Revoke cancela todos os links ativos do pedido e devolve quantos eram.
func Revoke(ctx context.Context, tx pgx.Tx, actor, orderID string) (int, error) {
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM app.orders WHERE id = $1)`, orderID).Scan(&exists); err != nil {
		return 0, apperr.FromDB(err)
	}
	if !exists {
		return 0, apperr.New(apperr.ErrNotFound, "pedido não encontrado")
	}
	rows, err := tx.Query(ctx, `
		UPDATE app.order_links SET revoked_at = now(), revoked_by = $2
		 WHERE order_id = $1 AND revoked_at IS NULL RETURNING id::text`, orderID, actor)
	if err != nil {
		return 0, apperr.FromDB(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return 0, apperr.FromDB(err)
	}
	for _, id := range ids {
		if err := audit.Record(ctx, tx, actor, "order_link.revoked", "order_link", id, nil, map[string]string{"order_id": orderID}); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

// Lookup é a consulta sem login. Código malformado, desconhecido, vencido ou cancelado devolvem
// o mesmo erro: quem tenta adivinhar não descobre qual é o caso. trackingOn liga a posição (D-09).
func Lookup(ctx context.Context, pool *pgxpool.Pool, code string, trackingOn bool) (View, error) {
	if !validCode(code) {
		return View{}, errNotFound
	}
	tx, err := pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return View{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	h := hashCode(code)
	if _, err := tx.Exec(ctx, `SELECT set_config('app.order_link_hash', $1, true)`, h); err != nil {
		return View{}, err
	}
	var linkID, tenantID string
	err = tx.QueryRow(ctx, `SELECT id::text, tenant_id::text FROM app.order_links WHERE code_hash = $1`, h).Scan(&linkID, &tenantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return View{}, errNotFound
	}
	if err != nil {
		return View{}, err
	}
	if _, err := tx.Exec(ctx,
		`SELECT set_config('app.tenant_id', $1, true), set_config('app.order_link_hash', '', true)`, tenantID); err != nil {
		return View{}, err
	}
	// Fim do pedido sem hora registrada dá NULL na comparação: o link não abre.
	var v View
	err = tx.QueryRow(ctx, `
		SELECT t.name, o.status
		  FROM app.order_links l
		  JOIN app.tenants t ON t.id = l.tenant_id
		  JOIN app.orders o ON o.tenant_id = l.tenant_id AND o.id = l.order_id
		  LEFT JOIN app.deliveries d ON d.tenant_id = o.tenant_id AND d.order_id = o.id
		 WHERE l.id = $1 AND l.revoked_at IS NULL AND now() < l.expires_at
		   AND (o.status NOT IN ('delivered', 'cancelled')
		        OR now() < CASE o.status WHEN 'delivered' THEN d.finished_at ELSE o.cancelled_at END + interval '2 hours')`,
		linkID).Scan(&v.StoreName, &v.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return View{}, errNotFound
	}
	if err != nil || !trackingOn || v.Status != "out_for_delivery" {
		return v, err
	}
	pos, err := position(ctx, tx, linkID)
	if err != nil {
		return View{}, err
	}
	v.Position, err = json.Marshal(pos)
	return v, err
}

// position devolve a posição do entregador só durante ESTA entrega (D-09, decisão 1): recebida
// depois da saída para ela, com ela como única a caminho, e longe das outras paradas da saída.
// nil quando qualquer condição falha. Coordenadas com 4 casas (~11 m): basta para acompanhar.
func position(ctx context.Context, tx pgx.Tx, linkID string) (*Position, error) {
	var p Position
	err := tx.QueryRow(ctx, `
		WITH mine AS (
		  SELECT d.id, d.courier_id, d.departed_at
		    FROM app.order_links l JOIN app.deliveries d ON d.order_id = l.order_id
		   WHERE l.id = $1 AND d.status = 'in_transit'),
		last AS (
		  SELECT p.location, p.accuracy_m, p.received_at
		    FROM mine m JOIN app.courier_positions p ON p.courier_id = m.courier_id AND p.received_at >= m.departed_at
		   ORDER BY p.received_at DESC LIMIT 1),
		others AS (
		  SELECT d.status, d.finished_at,
		         CASE WHEN o.addr_quality = 'confirmed_manual' THEN o.addr_location END AS loc
		    FROM mine m
		    JOIN app.deliveries d ON d.courier_id = m.courier_id AND d.id <> m.id
		    JOIN app.orders o ON o.id = d.order_id
		   WHERE d.status IN ('picked_up', 'in_transit')
		      OR (d.status IN ('delivered', 'failed') AND d.finished_at > now() - make_interval(secs => $4)))
		SELECT round(public.ST_Y(last.location::public.geometry)::numeric, 4)::float8,
		       round(public.ST_X(last.location::public.geometry)::numeric, 4)::float8,
		       last.accuracy_m::float8, extract(epoch FROM now() - last.received_at)::bigint,
		       last.received_at > now() - make_interval(secs => $5)
		  FROM last
		 WHERE NOT EXISTS (
		   SELECT 1 FROM others o
		    WHERE o.status = 'in_transit'
		       OR public.ST_DWithin(o.loc, last.location, $2 + last.accuracy_m)
		       OR (o.loc IS NULL AND (o.finished_at IS NULL OR o.finished_at > last.received_at - make_interval(secs => $3))))`,
		linkID, float64(hideNearM), hideAfterStop.Seconds(), recentStops.Seconds(), tracking.FreshFor.Seconds()).
		Scan(&p.Lat, &p.Lng, &p.AccuracyM, &p.AgeSeconds, &p.Fresh)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}
