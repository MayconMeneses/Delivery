// Package team cadastra e desativa os logins da equipe do estabelecimento (D-14).
//
// Quem pode mexer em quem está em access.Manages: o proprietário, em todos menos proprietários; o
// gerente, em entregador, atendente e despachante. Vale para o perfil que a pessoa tem e para o novo.
//
// Ordem de trava, igual em toda troca de acesso: usuário -> sessões -> entregador -> vínculo -> link.
package team

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/access"
	"github.com/delivery/backend/internal/audit"
	"github.com/delivery/backend/internal/auth"
	"github.com/delivery/backend/internal/couriers"
	"github.com/delivery/backend/internal/platform/apperr"
	"github.com/delivery/backend/internal/tenancy"
)

// Member é uma pessoa da equipe.
type Member struct {
	UserID  string `json:"user_id"`
	Name    string `json:"name"`
	Email   string `json:"email"`
	Phone   string `json:"phone"`
	Role    string `json:"role"`
	Status  string `json:"status"` // pending (sem senha ainda), active ou inactive
	Version int32  `json:"version"`
	// CanManage: quem está vendo pode mexer neste login.
	CanManage bool `json:"can_manage"`
}

// UnlinkedCourier é um entregador já cadastrado que ainda não tem login.
type UnlinkedCourier struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Phone string `json:"phone"`
}

// Team é a tela inteira: pessoas, perfis que quem vê pode dar e entregadores sem login.
type Team struct {
	Members  []Member          `json:"members"`
	Roles    []string          `json:"roles"`
	Unlinked []UnlinkedCourier `json:"unlinked_couriers"`
}

// Input é o cadastro ou a alteração de uma pessoa.
type Input struct {
	Name      string `json:"name"`
	Role      string `json:"role"`
	Email     string `json:"email"`
	Phone     string `json:"phone"`
	CourierID string `json:"courier_id"` // só ao cadastrar entregador que já existe sem login
}

const selectMember = `
	SELECT u.id::text, u.name, coalesce(u.email, ''), coalesce(u.phone, ''), m.role,
	       CASE WHEN m.revoked_at IS NOT NULL THEN 'inactive' WHEN u.password_set_at IS NULL THEN 'pending' ELSE 'active' END,
	       m.version
	  FROM app.memberships m JOIN app.users u ON u.id = m.user_id
	 WHERE m.tenant_id = app.current_tenant()`

func scan(row pgx.Row, actorRole string) (Member, error) {
	var m Member
	err := row.Scan(&m.UserID, &m.Name, &m.Email, &m.Phone, &m.Role, &m.Status, &m.Version)
	m.CanManage = access.Manages(actorRole, m.Role)
	return m, apperr.FromDB(err)
}

func get(ctx context.Context, tx pgx.Tx, p auth.Principal, userID string) (Member, error) {
	return scan(tx.QueryRow(ctx, selectMember+` AND u.id = $1`, userID), p.Role)
}

// List devolve a equipe: ativos antes dos desativados, por nome.
func List(ctx context.Context, tx pgx.Tx, p auth.Principal) (Team, error) {
	t := Team{Members: []Member{}, Roles: []string{}, Unlinked: []UnlinkedCourier{}}
	for _, r := range access.Roles() {
		if access.Manages(p.Role, r) {
			t.Roles = append(t.Roles, r)
		}
	}
	rows, err := tx.Query(ctx, selectMember+` ORDER BY m.revoked_at IS NOT NULL, lower(u.name), u.id LIMIT 500`)
	if err != nil {
		return t, apperr.FromDB(err)
	}
	if t.Members, err = pgx.AppendRows(t.Members, rows, func(r pgx.CollectableRow) (Member, error) { return scan(r, p.Role) }); err != nil {
		return t, apperr.FromDB(err)
	}
	rows, err = tx.Query(ctx, `
		SELECT id::text, name, phone FROM app.couriers
		 WHERE user_id IS NULL AND status <> 'inactive' ORDER BY lower(name), id LIMIT 200`)
	if err != nil {
		return t, apperr.FromDB(err)
	}
	t.Unlinked, err = pgx.AppendRows(t.Unlinked, rows, pgx.RowToStructByPos[UnlinkedCourier])
	return t, apperr.FromDB(err)
}

func mayManage(p auth.Principal, role string) error {
	if !access.Manages(p.Role, role) {
		return apperr.New(apperr.ErrForbidden, "seu perfil não pode mexer no login de quem tem o perfil %s", role)
	}
	return nil
}

func validName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 120 {
		return "", apperr.New(apperr.ErrInvalid, "informe o nome (até 120 letras)")
	}
	return name, nil
}

// contactTaken: o e-mail e o celular são únicos no sistema inteiro, não só neste estabelecimento.
func contactTaken(err error) error {
	if errors.Is(err, apperr.ErrConflict) {
		return apperr.New(apperr.ErrConflict, "este e-mail ou celular já é usado por outro login")
	}
	return err
}

// Create cadastra a pessoa, ainda sem senha: quem cadastrou gera em seguida o link de acesso.
func Create(ctx context.Context, tx pgx.Tx, p auth.Principal, in Input) (Member, error) {
	if err := mayManage(p, in.Role); err != nil {
		return Member{}, err
	}
	name, err := validName(in.Name)
	if err != nil {
		return Member{}, err
	}
	if in.CourierID != "" && in.Role != "courier" {
		return Member{}, apperr.New(apperr.ErrInvalid, "só o perfil de entregador usa um entregador já cadastrado")
	}
	uid, err := tenancy.CreateUser(ctx, tx, tenancy.NewUser{Email: in.Email, Phone: in.Phone, Name: name})
	if err != nil {
		return Member{}, contactTaken(err)
	}
	if err := tenancy.AddMember(ctx, tx, p.UserID, uid, in.Role); err != nil {
		return Member{}, err
	}
	switch {
	case in.CourierID != "":
		tag, err := tx.Exec(ctx, `
			UPDATE app.couriers SET user_id = $2, version = version + 1
			 WHERE id = $1 AND user_id IS NULL AND status <> 'inactive'`, in.CourierID, uid)
		if err != nil {
			return Member{}, apperr.FromDB(err)
		}
		if tag.RowsAffected() != 1 {
			return Member{}, apperr.New(apperr.ErrConflict, "este entregador já tem login ou não está mais no cadastro")
		}
		if err := audit.Record(ctx, tx, p.UserID, "courier.login_linked", "courier", in.CourierID, nil, map[string]string{"user_id": uid}); err != nil {
			return Member{}, err
		}
	case in.Role == "courier":
		_, phone, err := tenancy.Contact(in.Email, in.Phone)
		if err != nil {
			return Member{}, err
		}
		if _, err := couriers.Create(ctx, tx, p.UserID, couriers.CreateInput{UserID: uid, Name: name, Phone: phone}); err != nil {
			return Member{}, err
		}
	}
	return get(ctx, tx, p, uid)
}

// change confere quem pode, roda fn e só vale se ninguém tiver mudado o vínculo antes.
func change(ctx context.Context, tx pgx.Tx, p auth.Principal, userID string, version int32, action string,
	fn func(before Member) error) (Member, error) {
	before, err := get(ctx, tx, p, userID)
	if err != nil {
		return Member{}, err
	}
	if err := mayManage(p, before.Role); err != nil {
		return Member{}, err
	}
	if before.Version != version {
		return Member{}, apperr.New(apperr.ErrConflict, "o cadastro de %s mudou; confira a lista atual", before.Name)
	}
	if err := fn(before); err != nil {
		return Member{}, err
	}
	after, err := get(ctx, tx, p, userID)
	if err != nil {
		return Member{}, err
	}
	return after, audit.Record(ctx, tx, p.UserID, action, "user", userID, before, after)
}

// setMembership grava o vínculo se a versão ainda é a lida (e o perfil conferido, portanto, também).
func setMembership(ctx context.Context, tx pgx.Tx, before Member, set string, args ...any) error {
	tag, err := tx.Exec(ctx, `UPDATE app.memberships SET version = version + 1, `+set+`
		 WHERE tenant_id = app.current_tenant() AND user_id = $1 AND version = $2`, append([]any{before.UserID, before.Version}, args...)...)
	if err != nil {
		return apperr.FromDB(err)
	}
	if tag.RowsAffected() != 1 {
		return apperr.New(apperr.ErrConflict, "o cadastro de %s mudou; confira a lista atual", before.Name)
	}
	return nil
}

// stopCourier tira a pessoa da fila de entregas. Com entrega na mão, recusa: depois da coleta não dá
// para passar a outro, e sem login ela não conseguiria concluir.
func stopCourier(ctx context.Context, tx pgx.Tx, userID, name string) error {
	var id string
	err := tx.QueryRow(ctx, `SELECT id::text FROM app.couriers WHERE user_id = $1 FOR UPDATE`, userID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return apperr.FromDB(err)
	}
	var open int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM app.deliveries WHERE courier_id = $1 AND status IN ('assigned', 'picked_up', 'in_transit')`, id).Scan(&open); err != nil {
		return apperr.FromDB(err)
	}
	if open > 0 {
		return apperr.New(apperr.ErrConflict, "%s ainda tem entrega em aberto (%d): passe para outro entregador ou espere concluir", name, open)
	}
	_, err = tx.Exec(ctx, `UPDATE app.couriers SET status = 'inactive', version = version + 1 WHERE id = $1`, id)
	return apperr.FromDB(err)
}

// startCourier garante o cadastro de entregador de quem passa a ter (ou volta a ter) esse perfil.
func startCourier(ctx context.Context, tx pgx.Tx, m Member) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO app.couriers AS c (user_id, name, phone) VALUES ($1, $2, $3)
		ON CONFLICT (tenant_id, user_id) DO UPDATE SET status = 'offline', version = c.version + 1`, m.UserID, m.Name, m.Phone)
	return apperr.FromDB(err)
}

// Update troca nome, contato ou perfil.
func Update(ctx context.Context, tx pgx.Tx, p auth.Principal, userID string, in Input, version int32) (Member, error) {
	return change(ctx, tx, p, userID, version, "membership.updated", func(before Member) error {
		if err := mayManage(p, in.Role); err != nil {
			return err
		}
		name, err := validName(in.Name)
		if err != nil {
			return err
		}
		email, phone, err := tenancy.Contact(in.Email, in.Phone)
		if err != nil {
			return err
		}
		if before.Status == "inactive" {
			return apperr.New(apperr.ErrConflict, "%s está com o acesso desativado; reative antes de mudar", before.Name)
		}
		contact := email != before.Email || phone != before.Phone
		if contact || name != before.Name {
			if err := auth.CheckOnlyHere(ctx, tx, userID); err != nil {
				return err
			}
			if err := auth.AsUser(ctx, tx, userID, func() error {
				_, err := tx.Exec(ctx, `UPDATE app.users SET name = $2, email = nullif($3, ''), phone = nullif($4, '') WHERE id = $1`,
					userID, name, email, phone)
				return apperr.FromDB(err)
			}); err != nil {
				return contactTaken(err)
			}
		}
		if in.Role != before.Role {
			// A pessoa entra de novo, já com as telas do perfil novo.
			if _, err := auth.RevokeUserSessions(ctx, tx, p, userID, "perfil alterado"); err != nil {
				return err
			}
			if before.Role == "courier" {
				if err := stopCourier(ctx, tx, userID, before.Name); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE app.couriers SET name = $2, phone = coalesce(nullif($3, ''), phone), version = version + 1 WHERE user_id = $1`, userID, name, phone); err != nil {
			return apperr.FromDB(err)
		}
		if err := setMembership(ctx, tx, before, `role = $3`, in.Role); err != nil {
			return err
		}
		if in.Role == "courier" && before.Role != "courier" {
			if err := startCourier(ctx, tx, Member{UserID: userID, Name: name, Phone: phone}); err != nil {
				return err
			}
		}
		if contact { // o link pode ter ido para o contato antigo
			return auth.RevokeAccessLinks(ctx, tx, userID)
		}
		return nil
	})
}

// Deactivate tira o acesso na hora: derruba as sessões e cancela o link pendente. O histórico fica.
func Deactivate(ctx context.Context, tx pgx.Tx, p auth.Principal, userID string, version int32) (Member, error) {
	return change(ctx, tx, p, userID, version, "membership.deactivated", func(before Member) error {
		if before.Status == "inactive" {
			return apperr.New(apperr.ErrConflict, "%s já está com o acesso desativado", before.Name)
		}
		// Sessões antes do vínculo: sessionPrincipal trava as duas linhas nessa ordem.
		if _, err := auth.RevokeUserSessions(ctx, tx, p, userID, "acesso desativado"); err != nil {
			return err
		}
		if err := stopCourier(ctx, tx, userID, before.Name); err != nil {
			return err
		}
		if err := setMembership(ctx, tx, before, `revoked_at = now()`); err != nil {
			return err
		}
		return auth.RevokeAccessLinks(ctx, tx, userID)
	})
}

// Reactivate devolve o acesso, com a senha que a pessoa já tinha.
func Reactivate(ctx context.Context, tx pgx.Tx, p auth.Principal, userID string, version int32) (Member, error) {
	return change(ctx, tx, p, userID, version, "membership.reactivated", func(before Member) error {
		if before.Status != "inactive" {
			return apperr.New(apperr.ErrConflict, "%s já está com o acesso ativo", before.Name)
		}
		// Um login no mesmo instante da desativação pode ter deixado uma sessão, barrada só pelo vínculo.
		if _, err := auth.RevokeUserSessions(ctx, tx, p, userID, "acesso reativado"); err != nil {
			return err
		}
		if err := setMembership(ctx, tx, before, `revoked_at = NULL`); err != nil {
			return err
		}
		if before.Role == "courier" {
			return startCourier(ctx, tx, before)
		}
		return nil
	})
}
