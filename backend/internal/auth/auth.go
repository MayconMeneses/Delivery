// Package auth faz login, valida sessões revogáveis e aplica o limite de tentativas.
//
// Toda operação autenticada deve passar por InSession: ele valida a sessão DENTRO
// da mesma transação do comando e trava a linha da sessão (FOR SHARE). Uma
// revogação concorrente precisa da trava exclusiva da mesma linha, então as duas
// se serializam: ou o comando termina antes da revogação, ou ele vê a sessão
// revogada e não produz efeito (cenário crítico 10).
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/delivery/backend/internal/access"
	"github.com/delivery/backend/internal/audit"
	"github.com/delivery/backend/internal/platform/apperr"
	"github.com/delivery/backend/internal/platform/db"
	"github.com/delivery/backend/internal/platform/ids"
)

// Service concentra a configuração de autenticação.
type Service struct {
	Pool       *pgxpool.Pool
	SessionTTL time.Duration // validade absoluta da sessão
	Window     time.Duration // janela do limite de tentativas
	EmailLimit int           // tentativas por e-mail na janela
	IPLimit    int           // tentativas por IP na janela
	LinkLimit  int           // links de cliente inválidos por IP na janela
}

// New cria o serviço com os padrões do M1: sessão de 12 h; 5 tentativas por
// e-mail e 20 por IP a cada 15 min.
func New(pool *pgxpool.Pool) *Service {
	return &Service{Pool: pool, SessionTTL: 12 * time.Hour, Window: 15 * time.Minute, EmailLimit: 5, IPLimit: 20, LinkLimit: 30}
}

// Principal é quem executa o comando, já validado pelo backend.
type Principal struct {
	SessionID string
	TenantID  string
	UserID    string
	Role      string
}

// Scope devolve o contexto de banco equivalente.
func (p Principal) Scope() db.Scope { return db.Scope{TenantID: p.TenantID, UserID: p.UserID} }

type LoginInput struct {
	Email     string // e-mail ou celular (o nome ficou de quando era só e-mail)
	Password  string
	TenantID  string // obrigatório se o usuário tiver mais de um estabelecimento
	IP        string
	UserAgent string
}

type LoginResult struct {
	Token     string // entregue ao cliente uma única vez; o banco guarda só o hash
	Principal Principal
	ExpiresAt time.Time
}

var errBadCredentials = apperr.New(apperr.ErrUnauthenticated, "e-mail, celular ou senha incorretos")

// dummyHash equaliza o tempo de resposta quando o e-mail não existe.
var dummyHash = func() string {
	h, err := access.HashPassword("senha-inexistente-para-tempo-constante")
	if err != nil {
		panic(err)
	}
	return h
}()

// HashToken é o identificador gravado no banco para um token de sessão.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// raw abre uma transação sem tenant, apenas com os parâmetros nomeados.
func (s *Service) raw(ctx context.Context, settings map[string]string, fn func(pgx.Tx) error) error {
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for k, v := range settings {
		if _, err := tx.Exec(ctx, `SELECT set_config($1, $2, true)`, k, v); err != nil {
			return fmt.Errorf("definir %s: %w", k, err)
		}
	}
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func setConfig(ctx context.Context, tx pgx.Tx, k, v string) error {
	_, err := tx.Exec(ctx, `SELECT set_config($1, $2, true)`, k, v)
	return err
}

func emailKey(email string) string {
	sum := sha256.Sum256([]byte(email))
	return "e:" + hex.EncodeToString(sum[:16])
}

// throttle conta a tentativa ANTES de verificar a senha. Assim o teto vale mesmo
// com tentativas paralelas. O contador é gravado mesmo que a tentativa seja barrada.
func (s *Service) throttle(ctx context.Context, email, ip string) error {
	keys := []throttleKey{{emailKey(email), s.EmailLimit}}
	if ip != "" {
		keys = append(keys, throttleKey{"i:" + ip, s.IPLimit})
	}
	return s.throttleKeys(ctx, keys)
}

// CountLinkMiss conta um link de cliente que não abriu. Tem contador próprio ("l:"): quem usa a
// internet da loja não pode travar o login da equipe.
func (s *Service) CountLinkMiss(ctx context.Context, ip string) error {
	return s.throttleKeys(ctx, []throttleKey{{"l:" + ip, s.LinkLimit}})
}

type throttleKey struct {
	key   string
	limit int
}

func (s *Service) throttleKeys(ctx context.Context, keys []throttleKey) error {
	names := make([]string, len(keys))
	for i, k := range keys {
		names[i] = k.key
	}
	var blocked *apperr.RateLimitError
	err := s.raw(ctx, map[string]string{"app.throttle_keys": strings.Join(names, ",")}, func(tx pgx.Tx) error {
		for _, k := range keys {
			var attempts int
			var retry float64
			err := tx.QueryRow(ctx, `
				INSERT INTO app.login_throttle AS t (key, attempts, window_start) VALUES ($1, 1, now())
				ON CONFLICT (key) DO UPDATE SET
				  attempts     = CASE WHEN t.window_start <= now() - ($2::float8 * interval '1 second') THEN 1 ELSE t.attempts + 1 END,
				  window_start = CASE WHEN t.window_start <= now() - ($2::float8 * interval '1 second') THEN now() ELSE t.window_start END
				RETURNING attempts, extract(epoch FROM (window_start + ($2::float8 * interval '1 second') - now()))`,
				k.key, s.Window.Seconds()).Scan(&attempts, &retry)
			if err != nil {
				return apperr.FromDB(err)
			}
			if attempts > k.limit {
				sec := int(retry) + 1
				if blocked == nil || sec > blocked.RetryAfterSeconds {
					blocked = &apperr.RateLimitError{RetryAfterSeconds: sec}
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if blocked != nil {
		return blocked
	}
	return nil
}

func (s *Service) resetThrottle(ctx context.Context, email string) error {
	return s.resetThrottleKey(ctx, emailKey(email))
}

func (s *Service) resetThrottleKey(ctx context.Context, k string) error {
	return s.raw(ctx, map[string]string{"app.throttle_keys": k}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `UPDATE app.login_throttle SET attempts = 0 WHERE key = $1`, k)
		return err
	})
}

// Login valida a credencial e cria uma sessão no estabelecimento escolhido.
func (s *Service) Login(ctx context.Context, in LoginInput) (LoginResult, error) {
	if strings.TrimSpace(in.Email) == "" || in.Password == "" {
		return LoginResult{}, errBadCredentials
	}
	email, phone := access.ParseLogin(in.Email)
	login := email + phone // um dos dois é vazio
	if login == "" {       // não é e-mail nem celular: conta como tentativa e segue o mesmo caminho
		login = strings.ToLower(strings.TrimSpace(in.Email))
	}
	if err := s.throttle(ctx, login, in.IP); err != nil {
		return LoginResult{}, err
	}

	var out LoginResult
	err := s.raw(ctx, map[string]string{"app.auth_email": email, "app.auth_phone": phone}, func(tx pgx.Tx) error {
		var uid, hash string
		var disabled bool
		err := tx.QueryRow(ctx,
			`SELECT id::text, password_hash, disabled_at IS NOT NULL OR password_set_at IS NULL
			   FROM app.users WHERE email = nullif($1, '') OR phone = nullif($2, '')`, email, phone).
			Scan(&uid, &hash, &disabled)
		if errors.Is(err, pgx.ErrNoRows) {
			_, _ = access.VerifyPassword(in.Password, dummyHash)
			return errBadCredentials
		}
		if err != nil {
			return err
		}
		ok, err := access.VerifyPassword(in.Password, hash)
		if err != nil || !ok || disabled {
			return errBadCredentials
		}

		if err := setConfig(ctx, tx, "app.user_id", uid); err != nil {
			return err
		}
		// A senha pode ter sido trocada desde a leitura acima. A trava segura uma troca concorrente
		// até a sessão nova existir, e aí a troca a derruba.
		var current bool
		if err := tx.QueryRow(ctx,
			`SELECT password_hash = $2 AND disabled_at IS NULL FROM app.users WHERE id = $1 FOR SHARE`, uid, hash).
			Scan(&current); err != nil {
			return apperr.FromDB(err)
		}
		if !current {
			return errBadCredentials
		}
		rows, err := tx.Query(ctx,
			`SELECT tenant_id::text, role FROM app.memberships WHERE user_id = $1 AND revoked_at IS NULL ORDER BY created_at`, uid)
		if err != nil {
			return err
		}
		type m struct{ tenant, role string }
		var ms []m
		for rows.Next() {
			var x m
			if err := rows.Scan(&x.tenant, &x.role); err != nil {
				rows.Close()
				return err
			}
			ms = append(ms, x)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		var chosen *m
		switch {
		case in.TenantID != "":
			for i := range ms {
				if ms[i].tenant == in.TenantID {
					chosen = &ms[i]
				}
			}
			if chosen == nil {
				return errBadCredentials // não revela se o estabelecimento existe
			}
		case len(ms) == 1:
			chosen = &ms[0]
		case len(ms) == 0:
			return errBadCredentials
		default:
			return apperr.New(apperr.ErrInvalid, "usuário com mais de um estabelecimento: informe o estabelecimento")
		}

		if err := setConfig(ctx, tx, "app.tenant_id", chosen.tenant); err != nil {
			return err
		}
		token, err := newToken()
		if err != nil {
			return err
		}
		sid := ids.New()
		var exp time.Time
		err = tx.QueryRow(ctx, `
			INSERT INTO app.sessions (id, user_id, token_hash, expires_at, ip, user_agent)
			VALUES ($1, $2, $3, now() + ($4::float8 * interval '1 second'), nullif($5, ''), nullif($6, ''))
			RETURNING expires_at`,
			sid, uid, HashToken(token), s.SessionTTL.Seconds(), in.IP, in.UserAgent).Scan(&exp)
		if err != nil {
			return apperr.FromDB(err)
		}
		out = LoginResult{Token: token, ExpiresAt: exp,
			Principal: Principal{SessionID: sid, TenantID: chosen.tenant, UserID: uid, Role: chosen.role}}
		return audit.Record(ctx, tx, uid, "session.created", "session", sid, nil, map[string]string{"role": chosen.role})
	})
	if err != nil {
		return LoginResult{}, err
	}
	if err := s.resetThrottle(ctx, login); err != nil {
		return LoginResult{}, err
	}
	return out, nil
}

// InSession valida a sessão e a permissão e executa fn na mesma transação,
// com o contexto de tenant e de usuário vindos da sessão (nunca do cliente).
func (s *Service) InSession(ctx context.Context, token string, action access.Action,
	fn func(ctx context.Context, tx pgx.Tx, p Principal) error) error {
	return s.InSessionAny(ctx, token, []access.Action{action}, fn)
}

// InSessionAny é como InSession, mas basta uma das ações; lista vazia nega.
func (s *Service) InSessionAny(ctx context.Context, token string, actions []access.Action,
	fn func(ctx context.Context, tx pgx.Tx, p Principal) error) error {
	if len(actions) == 0 {
		return apperr.New(apperr.ErrForbidden, "nenhuma ação declarada")
	}
	tx, err := s.Pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	p, err := sessionPrincipal(ctx, tx, token)
	if err != nil {
		return err
	}
	allowed := false
	for _, a := range actions {
		allowed = allowed || access.Can(p.Role, a)
	}
	if !allowed {
		return apperr.New(apperr.ErrForbidden, "perfil %s sem permissão para %v", p.Role, actions)
	}
	if err := fn(ctx, tx, p); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// sessionPrincipal valida a sessão do token, põe o tenant e o usuário dela no contexto da
// transação e trava a sessão e o vínculo.
func sessionPrincipal(ctx context.Context, tx pgx.Tx, token string) (Principal, error) {
	if token == "" {
		return Principal{}, apperr.New(apperr.ErrUnauthenticated, "sessão ausente")
	}
	h := HashToken(token)
	if err := setConfig(ctx, tx, "app.session_token_hash", h); err != nil {
		return Principal{}, err
	}
	var p Principal
	err := tx.QueryRow(ctx, `SELECT id::text, tenant_id::text, user_id::text FROM app.sessions WHERE token_hash = $1`, h).
		Scan(&p.SessionID, &p.TenantID, &p.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Principal{}, apperr.New(apperr.ErrUnauthenticated, "sessão inválida")
	}
	if err != nil {
		return Principal{}, err
	}
	if _, err := tx.Exec(ctx,
		`SELECT set_config('app.tenant_id', $1, true), set_config('app.user_id', $2, true), set_config('app.session_token_hash', '', true)`,
		p.TenantID, p.UserID); err != nil {
		return Principal{}, err
	}

	// Trava compartilhada: serializa com revogação da sessão e do vínculo.
	var valid bool
	err = tx.QueryRow(ctx, `
		SELECT s.revoked_at IS NULL AND s.expires_at > now() AND m.revoked_at IS NULL AND u.disabled_at IS NULL, m.role
		  FROM app.sessions s
		  JOIN app.memberships m ON m.tenant_id = s.tenant_id AND m.user_id = s.user_id
		  JOIN app.users u ON u.id = s.user_id
		 WHERE s.id = $1
		 FOR SHARE OF s, m`, p.SessionID).Scan(&valid, &p.Role)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Principal{}, apperr.New(apperr.ErrUnauthenticated, "sessão inválida")
		}
		return Principal{}, apperr.FromDB(err)
	}
	if !valid {
		return Principal{}, apperr.New(apperr.ErrUnauthenticated, "sessão expirada ou revogada")
	}
	return p, nil
}

// Logout revoga a própria sessão.
func (s *Service) Logout(ctx context.Context, token string) error {
	return s.InSession(ctx, token, access.SessionsSelf, func(ctx context.Context, tx pgx.Tx, p Principal) error {
		return RevokeSession(ctx, tx, p, p.SessionID, "logout")
	})
}

// RevokeSession revoga uma sessão do tenant. A própria sessão exige sessions.self;
// a de outra pessoa exige sessions.revoke_any. Revogar de novo não tem efeito.
func RevokeSession(ctx context.Context, tx pgx.Tx, p Principal, sessionID, reason string) error {
	if strings.TrimSpace(reason) == "" {
		return apperr.New(apperr.ErrInvalid, "motivo da revogação é obrigatório")
	}
	var owner string
	var revoked bool
	err := tx.QueryRow(ctx, `SELECT user_id::text, revoked_at IS NOT NULL FROM app.sessions WHERE id = $1 FOR UPDATE`, sessionID).
		Scan(&owner, &revoked)
	if err != nil {
		return apperr.FromDB(err)
	}
	if err := mayRevoke(ctx, tx, p, owner); err != nil {
		return err
	}
	if revoked {
		return nil
	}
	if _, err := tx.Exec(ctx,
		`UPDATE app.sessions SET revoked_at = now(), revoked_by = $2, revoke_reason = $3 WHERE id = $1`,
		sessionID, p.UserID, reason); err != nil {
		return apperr.FromDB(err)
	}
	return audit.Record(ctx, tx, p.UserID, "session.revoked", "session", sessionID, nil, map[string]string{"reason": reason})
}

// mayRevoke: cada um encerra as próprias sessões; as de outra pessoa, só quem pode mexer no login
// dela (o gerente não derruba o proprietário nem outro gerente).
func mayRevoke(ctx context.Context, tx pgx.Tx, p Principal, userID string) error {
	if userID == p.UserID {
		return nil
	}
	if !access.Can(p.Role, access.SessionsRevokeAny) {
		return apperr.New(apperr.ErrForbidden, "sem permissão para encerrar a sessão de outra pessoa")
	}
	var role string
	err := tx.QueryRow(ctx, `SELECT role FROM app.memberships WHERE tenant_id = app.current_tenant() AND user_id = $1`, userID).Scan(&role)
	if err != nil {
		return apperr.FromDB(err)
	}
	if !access.Manages(p.Role, role) {
		return apperr.New(apperr.ErrForbidden, "seu perfil não pode encerrar a sessão desta pessoa")
	}
	return nil
}

// RevokeUserSessions revoga todas as sessões ativas de um usuário no tenant corrente.
func RevokeUserSessions(ctx context.Context, tx pgx.Tx, p Principal, userID, reason string) (int64, error) {
	if err := mayRevoke(ctx, tx, p, userID); err != nil {
		return 0, err
	}
	if strings.TrimSpace(reason) == "" {
		return 0, apperr.New(apperr.ErrInvalid, "motivo da revogação é obrigatório")
	}
	tag, err := tx.Exec(ctx, `
		UPDATE app.sessions SET revoked_at = now(), revoked_by = $2, revoke_reason = $3
		 WHERE user_id = $1 AND revoked_at IS NULL`, userID, p.UserID, reason)
	if err != nil {
		return 0, apperr.FromDB(err)
	}
	if err := audit.Record(ctx, tx, p.UserID, "session.revoked_all", "user", userID, nil,
		map[string]any{"reason": reason, "count": tag.RowsAffected()}); err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
