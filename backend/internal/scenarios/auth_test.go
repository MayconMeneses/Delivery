package scenarios

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/delivery/backend/internal/access"
	"github.com/delivery/backend/internal/auth"
	"github.com/delivery/backend/internal/deliveries"
	"github.com/delivery/backend/internal/idempotency"
	"github.com/delivery/backend/internal/orders"
	"github.com/delivery/backend/internal/platform/apperr"
	"github.com/delivery/backend/internal/platform/ids"
)

const testPassword = "senha-ficticia-123"

func uniqueIP() string { return "teste-" + ids.New()[:8] }

func login(t *testing.T, svc *auth.Service, email string) auth.LoginResult {
	t.Helper()
	r, err := svc.Login(context.Background(), auth.LoginInput{Email: email, Password: testPassword, IP: uniqueIP()})
	if err != nil {
		t.Fatalf("login %s: %v", email, err)
	}
	return r
}

func TestLoginAndLogout(t *testing.T) {
	f := newFixture(t, "login")
	svc := auth.New(appPool)
	ctx := context.Background()

	_, errWrong := svc.Login(ctx, auth.LoginInput{Email: f.ownerEmail, Password: "senha-errada-000", IP: uniqueIP()})
	_, errUnknown := svc.Login(ctx, auth.LoginInput{Email: "ninguem-" + ids.New()[:8] + "@teste.invalid", Password: testPassword, IP: uniqueIP()})
	if !errors.Is(errWrong, apperr.ErrUnauthenticated) || !errors.Is(errUnknown, apperr.ErrUnauthenticated) {
		t.Fatalf("credencial inválida: esperava não autenticado, veio %v / %v", errWrong, errUnknown)
	}
	if errWrong.Error() != errUnknown.Error() {
		t.Fatalf("mensagens diferentes revelam se o e-mail existe: %q x %q", errWrong, errUnknown)
	}

	r := login(t, svc, "  "+f.ownerEmail+"  ")
	if r.Principal.TenantID != f.tenantID || r.Principal.Role != "owner" || len(r.Token) < 40 {
		t.Fatalf("sessão inesperada: %+v", r.Principal)
	}
	err := svc.InSession(ctx, r.Token, access.OrdersRead, func(ctx context.Context, tx pgx.Tx, p auth.Principal) error {
		if _, err := orders.Get(ctx, tx, f.order.ID); err != nil {
			return err
		}
		var stored string
		if err := tx.QueryRow(ctx, `SELECT token_hash FROM app.sessions WHERE id = $1`, p.SessionID).Scan(&stored); err != nil {
			return err
		}
		if stored == r.Token || stored != auth.HashToken(r.Token) {
			return fmt.Errorf("token gravado sem hash")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("sessão válida falhou: %v", err)
	}

	if err := svc.Logout(ctx, r.Token); err != nil {
		t.Fatalf("logout: %v", err)
	}
	err = svc.InSession(ctx, r.Token, access.OrdersRead, func(context.Context, pgx.Tx, auth.Principal) error { return nil })
	if !errors.Is(err, apperr.ErrUnauthenticated) {
		t.Fatalf("sessão após logout: esperava não autenticado, veio %v", err)
	}
	if err := svc.InSession(ctx, "token-inventado", access.OrdersRead, func(context.Context, pgx.Tx, auth.Principal) error { return nil }); !errors.Is(err, apperr.ErrUnauthenticated) {
		t.Fatalf("token inventado: esperava não autenticado, veio %v", err)
	}
}

func TestLoginRateLimit(t *testing.T) {
	f := newFixture(t, "ratelimit")
	ctx := context.Background()

	t.Run("por e-mail, inclusive com a senha certa", func(t *testing.T) {
		svc := auth.New(appPool)
		svc.EmailLimit, svc.IPLimit = 3, 1000
		for i := 0; i < 3; i++ {
			_, err := svc.Login(ctx, auth.LoginInput{Email: f.ownerEmail, Password: "senha-errada-000", IP: uniqueIP()})
			if !errors.Is(err, apperr.ErrUnauthenticated) {
				t.Fatalf("tentativa %d: %v", i+1, err)
			}
		}
		_, err := svc.Login(ctx, auth.LoginInput{Email: f.ownerEmail, Password: testPassword, IP: uniqueIP()})
		var rl *apperr.RateLimitError
		if !errors.As(err, &rl) || rl.RetryAfterSeconds <= 0 {
			t.Fatalf("4ª tentativa: esperava bloqueio com tempo de espera, veio %v", err)
		}
		// Outro usuário não é afetado.
		if _, err := svc.Login(ctx, auth.LoginInput{Email: f.courierEmailA, Password: testPassword, IP: uniqueIP()}); err != nil {
			t.Fatalf("outro e-mail bloqueado indevidamente: %v", err)
		}
	})

	t.Run("por IP, com e-mails variados", func(t *testing.T) {
		svc := auth.New(appPool)
		svc.EmailLimit, svc.IPLimit = 1000, 4
		ip := uniqueIP()
		for i := 0; i < 4; i++ {
			_, err := svc.Login(ctx, auth.LoginInput{Email: fmt.Sprintf("x%d-%s@teste.invalid", i, ids.New()[:6]), Password: "qualquer-senha-1", IP: ip})
			if !errors.Is(err, apperr.ErrUnauthenticated) {
				t.Fatalf("tentativa %d: %v", i+1, err)
			}
		}
		_, err := svc.Login(ctx, auth.LoginInput{Email: f.courierEmailA, Password: testPassword, IP: ip})
		if !errors.Is(err, apperr.ErrRateLimited) {
			t.Fatalf("5ª tentativa do mesmo IP: esperava bloqueio, veio %v", err)
		}
	})

	t.Run("teto vale com tentativas paralelas", func(t *testing.T) {
		g := newFixture(t, "ratelimit-paralelo")
		svc := auth.New(appPool)
		svc.EmailLimit, svc.IPLimit = 5, 1000
		var wg sync.WaitGroup
		var mu sync.Mutex
		checked, limited := 0, 0
		for i := 0; i < 20; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := svc.Login(ctx, auth.LoginInput{Email: g.ownerEmail, Password: "senha-errada-000", IP: uniqueIP()})
				mu.Lock()
				defer mu.Unlock()
				switch {
				case errors.Is(err, apperr.ErrRateLimited):
					limited++
				case errors.Is(err, apperr.ErrUnauthenticated):
					checked++
				default:
					t.Errorf("erro inesperado: %v", err)
				}
			}()
		}
		wg.Wait()
		if checked != 5 || limited != 15 {
			t.Fatalf("esperava 5 senhas verificadas e 15 bloqueios, veio %d e %d", checked, limited)
		}
	})
}

func TestPermissionMatrixEnforcedPerSession(t *testing.T) {
	f := newFixture(t, "permissoes")
	svc := auth.New(appPool)
	ctx := context.Background()
	courier := login(t, svc, f.courierEmailA)

	called := false
	for _, a := range []access.Action{access.OrdersCancel, access.DeliveriesAssign, access.CustomersRead, access.AuditRead, access.SessionsRevokeAny} {
		err := svc.InSession(ctx, courier.Token, a, func(context.Context, pgx.Tx, auth.Principal) error { called = true; return nil })
		if !errors.Is(err, apperr.ErrForbidden) {
			t.Errorf("entregador em %s: esperava acesso negado, veio %v", a, err)
		}
	}
	if called {
		t.Fatal("comando negado chegou a executar")
	}
	if err := svc.InSession(ctx, courier.Token, access.DeliveriesCourierOps, func(context.Context, pgx.Tx, auth.Principal) error { return nil }); err != nil {
		t.Fatalf("entregador na própria operação: %v", err)
	}

	// Entregador não revoga sessão de outra pessoa, mesmo pela função de domínio.
	owner := login(t, svc, f.ownerEmail)
	err := svc.InSession(ctx, courier.Token, access.SessionsSelf, func(ctx context.Context, tx pgx.Tx, p auth.Principal) error {
		return auth.RevokeSession(ctx, tx, p, owner.Principal.SessionID, "tentativa indevida")
	})
	if !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("entregador revogando sessão do dono: esperava acesso negado, veio %v", err)
	}
	// Sessão de outro tenant é invisível: devolve não encontrado.
	other := newFixture(t, "permissoes-outro")
	otherOwner := login(t, svc, other.ownerEmail)
	err = svc.InSession(ctx, owner.Token, access.SessionsRevokeAny, func(ctx context.Context, tx pgx.Tx, p auth.Principal) error {
		return auth.RevokeSession(ctx, tx, p, otherOwner.Principal.SessionID, "outro tenant")
	})
	if !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("revogar sessão de outro tenant: esperava não encontrado, veio %v", err)
	}
}

// readyAndPickedUp atribui a entrega ao entregador A, deixa o pedido pronto e faz a coleta.
func readyAndPickedUp(t *testing.T, f fixture) deliveries.Delivery {
	t.Helper()
	var d deliveries.Delivery
	err := in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		if d, err = deliveries.Assign(ctx, tx, f.ownerID, f.order.DeliveryID, f.courierA.ID, 1); err != nil {
			return err
		}
		_, err = orders.Advance(ctx, tx, f.ownerID, f.order.ID, orders.StatusReady, f.order.Version)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	err = in(t, f.asUser(f.courierUA), func(ctx context.Context, tx pgx.Tx) error {
		var err error
		d, err = deliveries.PickUp(ctx, tx, f.courierUA, d.ID, d.Version)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// departCmd é o comando "saí para entrega" que o aplicativo guarda offline com chave própria.
func departCmd(svc *auth.Service, token, key string, d deliveries.Delivery) error {
	return svc.InSession(context.Background(), token, access.DeliveriesCourierOps, func(ctx context.Context, tx pgx.Tx, p auth.Principal) error {
		req := map[string]any{"delivery_id": d.ID, "expected_version": d.Version}
		_, _, err := idempotency.Run(ctx, tx, p.UserID, key, "delivery.depart", req, func() (any, error) {
			return deliveries.Depart(ctx, tx, p.UserID, d.ID, d.Version)
		})
		return err
	})
}

// Cenário crítico 10: uma sessão é revogada e comandos locais chegam depois.
func TestRevokedSessionRejectsLateCommands(t *testing.T) {
	f := newFixture(t, "cenario10")
	svc := auth.New(appPool)
	ctx := context.Background()
	d := readyAndPickedUp(t, f)
	courier := login(t, svc, f.courierEmailA)
	owner := login(t, svc, f.ownerEmail)
	key := "offline-depart-" + d.ID

	// O gerente revoga todas as sessões do entregador (ex.: aparelho perdido).
	err := svc.InSession(ctx, owner.Token, access.SessionsRevokeAny, func(ctx context.Context, tx pgx.Tx, p auth.Principal) error {
		n, err := auth.RevokeUserSessions(ctx, tx, p, f.courierUA, "aparelho perdido")
		if err == nil && n < 1 {
			err = fmt.Errorf("nenhuma sessão revogada")
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	// O comando guardado offline chega depois: recusado, sem efeito e sem consumir a chave.
	if err := departCmd(svc, courier.Token, key, d); !errors.Is(err, apperr.ErrUnauthenticated) {
		t.Fatalf("comando atrasado com sessão revogada: esperava não autenticado, veio %v", err)
	}
	var keys int
	_ = in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
		cur, err := deliveries.Get(ctx, tx, d.ID)
		if err != nil {
			return err
		}
		if cur.Status != deliveries.StatusPickedUp || cur.Version != d.Version {
			t.Errorf("entrega mudou com sessão revogada: %+v", cur)
		}
		return tx.QueryRow(ctx, `SELECT count(*) FROM app.idempotency_keys WHERE key = $1`, key).Scan(&keys)
	})
	if keys != 0 {
		t.Fatalf("chave de idempotência consumida por comando recusado")
	}

	// Depois de novo login, o mesmo comando (mesma chave) vale uma única vez.
	again := login(t, svc, f.courierEmailA)
	if err := departCmd(svc, again.Token, key, d); err != nil {
		t.Fatalf("reenvio após novo login: %v", err)
	}
	if err := departCmd(svc, again.Token, key, d); err != nil {
		t.Fatalf("segundo reenvio deveria ser replay: %v", err)
	}
	_ = in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
		cur, err := deliveries.Get(ctx, tx, d.ID)
		if err != nil {
			return err
		}
		if cur.Status != deliveries.StatusInTransit || cur.Version != d.Version+1 {
			t.Errorf("esperava uma única transição para in_transit, veio %+v", cur)
		}
		return nil
	})
}

// Cenário 10 sob concorrência: revogação e comando ao mesmo tempo nunca deixam
// efeito de uma sessão já revogada. Ou o comando vence (e a entrega muda), ou é recusado.
func TestRevocationRacesWithCommand(t *testing.T) {
	svc := auth.New(appPool)
	ctx := context.Background()
	for round := 0; round < 5; round++ {
		f := newFixture(t, fmt.Sprintf("cenario10-corrida-%d", round))
		d := readyAndPickedUp(t, f)
		courier := login(t, svc, f.courierEmailA)
		owner := login(t, svc, f.ownerEmail)

		var wg sync.WaitGroup
		var cmdErr, revErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			cmdErr = departCmd(svc, courier.Token, "race-"+d.ID, d)
		}()
		go func() {
			defer wg.Done()
			revErr = svc.InSession(ctx, owner.Token, access.SessionsRevokeAny, func(ctx context.Context, tx pgx.Tx, p auth.Principal) error {
				return auth.RevokeSession(ctx, tx, p, courier.Principal.SessionID, "corrida")
			})
		}()
		wg.Wait()
		t.Logf("rodada %d: resultado do comando = %v", round, cmdErr)
		if revErr != nil {
			t.Fatalf("rodada %d: revogação falhou: %v", round, revErr)
		}
		_ = in(t, f.dispatcher, func(ctx context.Context, tx pgx.Tx) error {
			cur, err := deliveries.Get(ctx, tx, d.ID)
			if err != nil {
				return err
			}
			switch {
			case cmdErr == nil && cur.Status != deliveries.StatusInTransit:
				t.Errorf("rodada %d: comando aceito sem efeito: %+v", round, cur)
			case errors.Is(cmdErr, apperr.ErrUnauthenticated) && cur.Status != deliveries.StatusPickedUp:
				t.Errorf("rodada %d: comando recusado mas a entrega mudou: %+v", round, cur)
			case cmdErr != nil && !errors.Is(cmdErr, apperr.ErrUnauthenticated):
				t.Errorf("rodada %d: erro inesperado: %v", round, cmdErr)
			}
			return nil
		})
		// Depois da corrida, a sessão está revogada de qualquer forma.
		if err := departCmd(svc, courier.Token, "after-"+d.ID, d); !errors.Is(err, apperr.ErrUnauthenticated) {
			t.Fatalf("rodada %d: sessão revogada ainda aceita comandos: %v", round, err)
		}
	}
}
