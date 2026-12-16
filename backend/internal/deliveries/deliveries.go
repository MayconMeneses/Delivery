// Package deliveries controla o ciclo da entrega e a atribuição manual.
//
// Este módulo é dono das transições de entrega e, junto com elas, das mudanças de
// status do pedido que decorrem da entrega (saiu, entregue, insucesso).
//
// Concorrência: todo comando recebe a versão esperada e atualiza com
// "WHERE version = $esperada". Dois despachantes com a mesma versão disputam o
// bloqueio da linha; o segundo reavalia o WHERE, não encontra a versão e recebe
// ErrConflict. O índice parcial delivery_assignments_one_active garante, no banco,
// no máximo uma atribuição ativa por entrega.
//
// Ordem de bloqueio (obrigatória em todo o backend): entregador -> pedido -> entrega.
// Quem precisa travar pedido e entrega trava o pedido primeiro. Inverter essa ordem
// gera deadlock entre cancelamento e coleta (coberto por TestConcurrentCancelVsPickup).
package deliveries

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/audit"
	"github.com/delivery/backend/internal/platform/apperr"
)

const (
	StatusPending   = "pending"
	StatusAssigned  = "assigned"
	StatusPickedUp  = "picked_up"
	StatusInTransit = "in_transit"
	StatusDelivered = "delivered"
	StatusFailed    = "failed"
	StatusCancelled = "cancelled"
)

var transitions = map[string][]string{
	StatusPending:   {StatusAssigned, StatusCancelled},
	StatusAssigned:  {StatusAssigned, StatusPending, StatusPickedUp, StatusCancelled},
	StatusPickedUp:  {StatusInTransit},
	StatusInTransit: {StatusDelivered, StatusFailed},
}

// CanTransition informa se a máquina de estados permite from -> to.
func CanTransition(from, to string) bool {
	for _, s := range transitions[from] {
		if s == to {
			return true
		}
	}
	return false
}

type Delivery struct {
	ID            string `json:"id"`
	OrderID       string `json:"order_id"`
	Status        string `json:"status"`
	CourierID     string `json:"courier_id,omitempty"`
	FailureReason string `json:"failure_reason,omitempty"`
	Version       int32  `json:"version"`
}

const cols = `id, order_id, status, coalesce(courier_id::text, ''), coalesce(failure_reason, ''), version`

func scan(row pgx.Row) (Delivery, error) {
	var d Delivery
	err := row.Scan(&d.ID, &d.OrderID, &d.Status, &d.CourierID, &d.FailureReason, &d.Version)
	return d, apperr.FromDB(err)
}

// Get busca uma entrega do tenant corrente.
func Get(ctx context.Context, tx pgx.Tx, id string) (Delivery, error) {
	return scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM app.deliveries WHERE id = $1`, id))
}

// CreateForOrder abre a entrega pendente de um pedido.
func CreateForOrder(ctx context.Context, tx pgx.Tx, orderID string) (Delivery, error) {
	return scan(tx.QueryRow(ctx, `INSERT INTO app.deliveries (order_id) VALUES ($1) RETURNING `+cols, orderID))
}

// conflictOrNotFound explica por que um UPDATE condicionado não afetou linhas.
func conflictOrNotFound(ctx context.Context, tx pgx.Tx, id string, expectedVersion int32, want string) error {
	cur, err := Get(ctx, tx, id)
	if err != nil {
		return err
	}
	if cur.Version != expectedVersion {
		return apperr.New(apperr.ErrConflict, "entrega mudou (versão atual %d, status %s)", cur.Version, cur.Status)
	}
	return apperr.New(apperr.ErrConflict, "transição %s -> %s não permitida", cur.Status, want)
}

// Assign atribui (ou reatribui, antes da coleta) a entrega a um entregador disponível.
func Assign(ctx context.Context, tx pgx.Tx, actor, deliveryID, courierID string, expectedVersion int32) (Delivery, error) {
	var courierStatus string
	// Bloqueia o entregador para revalidar a disponibilidade no momento da atribuição.
	err := tx.QueryRow(ctx, `SELECT status FROM app.couriers WHERE id = $1 FOR UPDATE`, courierID).Scan(&courierStatus)
	if err != nil {
		return Delivery{}, apperr.FromDB(err)
	}
	if courierStatus != "available" {
		return Delivery{}, apperr.New(apperr.ErrConflict, "entregador não está disponível (%s)", courierStatus)
	}

	d, err := scan(tx.QueryRow(ctx, `
		UPDATE app.deliveries
		   SET courier_id = $2, status = 'assigned', assigned_at = now(), version = version + 1
		 WHERE id = $1 AND version = $3 AND status IN ('pending','assigned')
		   AND courier_id IS DISTINCT FROM $2::uuid
		RETURNING `+cols, deliveryID, courierID, expectedVersion))
	if apperr.IsNotFound(err) {
		return Delivery{}, conflictOrNotFound(ctx, tx, deliveryID, expectedVersion, StatusAssigned)
	}
	if err != nil {
		return Delivery{}, err
	}
	// Quem tinha a entrega antes vai para o registro: o aviso em tempo real chega a ele também.
	var before any // nil quando não havia entregador
	var prev string
	err = tx.QueryRow(ctx, `
		UPDATE app.delivery_assignments SET ended_at = now(), end_reason = 'reassigned'
		 WHERE delivery_id = $1 AND ended_at IS NULL
		RETURNING courier_id::text`, deliveryID).Scan(&prev)
	switch {
	case err == nil:
		before = map[string]string{"courier_id": prev}
	case !errors.Is(err, pgx.ErrNoRows):
		return Delivery{}, apperr.FromDB(err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO app.delivery_assignments (delivery_id, courier_id, assigned_by)
		VALUES ($1, $2, nullif($3, '')::uuid)`, deliveryID, courierID, actor); err != nil {
		return Delivery{}, apperr.FromDB(err)
	}
	return d, audit.Record(ctx, tx, actor, "delivery.assigned", "delivery", d.ID, before, d)
}

// courierStep executa um passo feito pelo próprio entregador atribuído.
type courierStep struct {
	from, to      string
	orderFrom     []string // status do pedido exigido (vazio = qualquer)
	orderTo       string   // novo status do pedido (vazio = não muda)
	stampColumn   string
	assignmentEnd string
	failureReason string
	auditAction   string
}

func runCourierStep(ctx context.Context, tx pgx.Tx, actorUserID, deliveryID string, expectedVersion int32, s courierStep) (Delivery, error) {
	var status, orderID, orderStatus, courierUser string
	var version int32
	// order_id da entrega é imutável: pode ser lido sem trava para travar o pedido primeiro.
	if err := tx.QueryRow(ctx, `SELECT order_id FROM app.deliveries WHERE id = $1`, deliveryID).Scan(&orderID); err != nil {
		return Delivery{}, apperr.FromDB(err)
	}
	if err := tx.QueryRow(ctx, `SELECT status FROM app.orders WHERE id = $1 FOR UPDATE`, orderID).Scan(&orderStatus); err != nil {
		return Delivery{}, apperr.FromDB(err)
	}
	err := tx.QueryRow(ctx, `
		SELECT d.status, d.version, coalesce(c.user_id::text, '')
		  FROM app.deliveries d
		  LEFT JOIN app.couriers c ON c.tenant_id = d.tenant_id AND c.id = d.courier_id
		 WHERE d.id = $1
		 FOR UPDATE OF d`, deliveryID).Scan(&status, &version, &courierUser)
	if err != nil {
		return Delivery{}, apperr.FromDB(err)
	}
	if courierUser == "" || courierUser != actorUserID {
		return Delivery{}, apperr.New(apperr.ErrForbidden, "somente o entregador atribuído pode executar este passo")
	}
	if version != expectedVersion {
		return Delivery{}, apperr.New(apperr.ErrConflict, "entrega mudou (versão atual %d, status %s)", version, status)
	}
	if status != s.from || !CanTransition(s.from, s.to) {
		return Delivery{}, apperr.New(apperr.ErrConflict, "transição %s -> %s não permitida", status, s.to)
	}
	if len(s.orderFrom) > 0 && !contains(s.orderFrom, orderStatus) {
		return Delivery{}, apperr.New(apperr.ErrConflict, "pedido está em %s; exigido: %v", orderStatus, s.orderFrom)
	}

	d, err := scan(tx.QueryRow(ctx, `
		UPDATE app.deliveries SET status = $2, version = version + 1, `+s.stampColumn+` = now(),
		       failure_reason = nullif($3, '')
		 WHERE id = $1 RETURNING `+cols, deliveryID, s.to, s.failureReason))
	if err != nil {
		return Delivery{}, err
	}
	if s.orderTo != "" {
		if _, err := tx.Exec(ctx, `UPDATE app.orders SET status = $2, version = version + 1, updated_at = now() WHERE id = $1`,
			orderID, s.orderTo); err != nil {
			return Delivery{}, apperr.FromDB(err)
		}
	}
	if s.assignmentEnd != "" {
		if _, err := tx.Exec(ctx, `
			UPDATE app.delivery_assignments SET ended_at = now(), end_reason = $2
			 WHERE delivery_id = $1 AND ended_at IS NULL`, deliveryID, s.assignmentEnd); err != nil {
			return Delivery{}, apperr.FromDB(err)
		}
	}
	return d, audit.Record(ctx, tx, actorUserID, s.auditAction, "delivery", d.ID,
		map[string]string{"status": status}, stepRecord(ctx, d))
}

// PickUp registra a coleta. Exige pedido pronto (invariante 3).
func PickUp(ctx context.Context, tx pgx.Tx, actorUserID, deliveryID string, expectedVersion int32) (Delivery, error) {
	return runCourierStep(ctx, tx, actorUserID, deliveryID, expectedVersion, courierStep{
		from: StatusAssigned, to: StatusPickedUp, orderFrom: []string{"ready"}, orderTo: "out_for_delivery",
		stampColumn: "picked_up_at", auditAction: "delivery.picked_up",
	})
}

// Depart registra a saída para entrega.
func Depart(ctx context.Context, tx pgx.Tx, actorUserID, deliveryID string, expectedVersion int32) (Delivery, error) {
	return runCourierStep(ctx, tx, actorUserID, deliveryID, expectedVersion, courierStep{
		from: StatusPickedUp, to: StatusInTransit, stampColumn: "departed_at", auditAction: "delivery.departed",
	})
}

// Complete conclui a entrega.
func Complete(ctx context.Context, tx pgx.Tx, actorUserID, deliveryID string, expectedVersion int32) (Delivery, error) {
	return runCourierStep(ctx, tx, actorUserID, deliveryID, expectedVersion, courierStep{
		from: StatusInTransit, to: StatusDelivered, orderTo: "delivered",
		stampColumn: "finished_at", assignmentEnd: "completed", auditAction: "delivery.completed",
	})
}

// Fail registra insucesso. Nova tentativa e devolução entram em incremento posterior.
func Fail(ctx context.Context, tx pgx.Tx, actorUserID, deliveryID string, expectedVersion int32, reason string) (Delivery, error) {
	if reason == "" {
		return Delivery{}, apperr.New(apperr.ErrInvalid, "motivo do insucesso é obrigatório")
	}
	return runCourierStep(ctx, tx, actorUserID, deliveryID, expectedVersion, courierStep{
		from: StatusInTransit, to: StatusFailed, orderTo: "delivery_failed",
		stampColumn: "finished_at", assignmentEnd: "failed", failureReason: reason, auditAction: "delivery.failed",
	})
}

// CancelForOrder cancela a entrega de um pedido cancelado. Depois da coleta, recusa:
// a custódia exige fluxo explícito de devolução (invariante 5).
func CancelForOrder(ctx context.Context, tx pgx.Tx, actor, orderID string) error {
	var id, status, courierID string
	err := tx.QueryRow(ctx, `SELECT id, status, coalesce(courier_id::text, '') FROM app.deliveries WHERE order_id = $1 FOR UPDATE`, orderID).
		Scan(&id, &status, &courierID)
	if err != nil {
		return apperr.FromDB(err)
	}
	if !CanTransition(status, StatusCancelled) {
		return apperr.New(apperr.ErrConflict, "entrega em %s não pode ser cancelada automaticamente", status)
	}
	if _, err := tx.Exec(ctx, `UPDATE app.deliveries SET status = 'cancelled', version = version + 1, finished_at = now() WHERE id = $1`, id); err != nil {
		return apperr.FromDB(err)
	}
	if _, err := tx.Exec(ctx, `
		UPDATE app.delivery_assignments SET ended_at = now(), end_reason = 'cancelled'
		 WHERE delivery_id = $1 AND ended_at IS NULL`, id); err != nil {
		return apperr.FromDB(err)
	}
	// courier_id no registro: o aviso em tempo real chega ao entregador que tinha a entrega.
	before := map[string]string{"status": status}
	if courierID != "" {
		before["courier_id"] = courierID
	}
	return audit.Record(ctx, tx, actor, "delivery.cancelled", "delivery", id, before, nil)
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

func list(ctx context.Context, tx pgx.Tx, q string, args ...any) ([]Delivery, error) {
	rows, err := tx.Query(ctx, q, args...)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	defer rows.Close()
	out := []Delivery{}
	for rows.Next() {
		d, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, apperr.FromDB(rows.Err())
}

// ListForCourierUser devolve as entregas em andamento do entregador vinculado ao usuário.
func ListForCourierUser(ctx context.Context, tx pgx.Tx, userID string) ([]Delivery, error) {
	return list(ctx, tx, `SELECT `+cols+` FROM app.deliveries
		 WHERE courier_id IN (SELECT id FROM app.couriers WHERE user_id = $1)
		   AND status IN ('assigned', 'picked_up', 'in_transit')
		 ORDER BY created_at LIMIT 100`, userID)
}
