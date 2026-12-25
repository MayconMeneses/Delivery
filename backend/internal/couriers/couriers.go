// Package couriers mantém o cadastro e a disponibilidade dos entregadores.
package couriers

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/audit"
	"github.com/delivery/backend/internal/platform/apperr"
)

type Courier struct {
	ID      string `json:"id"`
	UserID  string `json:"user_id,omitempty"`
	Name    string `json:"name"`
	Phone   string `json:"phone"`
	Vehicle string `json:"vehicle"`
	Status  string `json:"status"`
	Version int32  `json:"version"`
}

type CreateInput struct {
	UserID  string `json:"user_id"` // vínculo de acesso do entregador (perfil courier); opcional
	Name    string `json:"name"`
	Phone   string `json:"phone"`
	Vehicle string `json:"vehicle"`
}

var validStatus = map[string]bool{"offline": true, "available": true, "inactive": true}

const cols = `id, coalesce(user_id::text, ''), name, phone, vehicle, status, version`

func scan(row pgx.Row) (Courier, error) {
	var c Courier
	err := row.Scan(&c.ID, &c.UserID, &c.Name, &c.Phone, &c.Vehicle, &c.Status, &c.Version)
	return c, apperr.FromDB(err)
}

// Create cadastra o entregador. A FK composta exige que o usuário seja membro do mesmo tenant.
func Create(ctx context.Context, tx pgx.Tx, actor string, in CreateInput) (Courier, error) {
	if strings.TrimSpace(in.Name) == "" {
		return Courier{}, apperr.New(apperr.ErrInvalid, "nome do entregador é obrigatório")
	}
	if in.Vehicle == "" {
		in.Vehicle = "motorcycle"
	}
	c, err := scan(tx.QueryRow(ctx, `
		INSERT INTO app.couriers (user_id, name, phone, vehicle)
		VALUES (nullif($1, '')::uuid, $2, $3, $4) RETURNING `+cols,
		in.UserID, strings.TrimSpace(in.Name), in.Phone, in.Vehicle))
	if err != nil {
		return Courier{}, err
	}
	return c, audit.Record(ctx, tx, actor, "courier.created", "courier", c.ID, nil, c)
}

// SetStatus muda a disponibilidade. A atribuição revalida a disponibilidade no momento do comando.
func SetStatus(ctx context.Context, tx pgx.Tx, actor, id, status string) (Courier, error) {
	if !validStatus[status] {
		return Courier{}, apperr.New(apperr.ErrInvalid, "situação desconhecida: %s", status)
	}
	if status != "inactive" {
		// Quem perdeu o acesso não recebe entrega: não teria como registrar os passos.
		var blocked bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM app.couriers c
			  JOIN app.memberships m ON m.tenant_id = c.tenant_id AND m.user_id = c.user_id
			 WHERE c.id = $1 AND (m.revoked_at IS NOT NULL OR m.role <> 'courier'))`, id).Scan(&blocked); err != nil {
			return Courier{}, apperr.FromDB(err)
		}
		if blocked {
			return Courier{}, apperr.New(apperr.ErrConflict, "este entregador está sem acesso; reative na tela Equipe")
		}
	}
	c, err := scan(tx.QueryRow(ctx, `
		UPDATE app.couriers SET status = $2, version = version + 1 WHERE id = $1 RETURNING `+cols, id, status))
	if err != nil {
		return Courier{}, err
	}
	return c, audit.Record(ctx, tx, actor, "courier.status_changed", "courier", c.ID, nil, map[string]string{"status": status})
}

// Get busca um entregador do tenant corrente.
func Get(ctx context.Context, tx pgx.Tx, id string) (Courier, error) {
	return scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM app.couriers WHERE id = $1`, id))
}

// GetByUser busca o entregador vinculado ao usuário no tenant corrente.
func GetByUser(ctx context.Context, tx pgx.Tx, userID string) (Courier, error) {
	return scan(tx.QueryRow(ctx, `SELECT `+cols+` FROM app.couriers WHERE user_id = $1`, userID))
}

// List devolve os entregadores do tenant, por nome.
func List(ctx context.Context, tx pgx.Tx) ([]Courier, error) {
	rows, err := tx.Query(ctx, `SELECT `+cols+` FROM app.couriers ORDER BY name, id LIMIT 500`)
	if err != nil {
		return nil, apperr.FromDB(err)
	}
	defer rows.Close()
	out := []Courier{}
	for rows.Next() {
		c, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, apperr.FromDB(rows.Err())
}
