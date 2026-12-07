-- M1: autenticação com sessões revogáveis e limite de tentativas de login.
-- Regras:
--   * o token da sessão nunca é gravado; só o SHA-256 dele (hex);
--   * a sessão pertence a um vínculo (tenant_id, user_id) existente (FK composta);
--   * antes de existir tenant no contexto, o backend só enxerga a linha que ele
--     mesmo nomeou na transação (app.auth_email, app.session_token_hash, app.throttle_keys);
--   * a aplicação não apaga nada: revogação é UPDATE de revoked_at.

-- +goose Up
CREATE TABLE app.sessions (
  id             uuid PRIMARY KEY,
  tenant_id      uuid NOT NULL DEFAULT app.current_tenant(),
  user_id        uuid NOT NULL,
  token_hash     text NOT NULL UNIQUE CHECK (token_hash ~ '^[0-9a-f]{64}$'),
  created_at     timestamptz NOT NULL DEFAULT now(),
  expires_at     timestamptz NOT NULL,
  revoked_at     timestamptz,
  revoked_by     uuid,
  revoke_reason  text,
  user_agent     text,
  ip             text,
  CHECK (expires_at > created_at),
  CHECK ((revoked_at IS NULL) = (revoke_reason IS NULL)),
  FOREIGN KEY (tenant_id, user_id) REFERENCES app.memberships (tenant_id, user_id)
);
CREATE INDEX sessions_user_idx ON app.sessions (tenant_id, user_id) WHERE revoked_at IS NULL;

ALTER TABLE app.sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.sessions FORCE ROW LEVEL SECURITY;
-- Leitura: a sessão cujo hash o backend apresentou, ou sessões do tenant corrente.
CREATE POLICY sessions_read ON app.sessions FOR SELECT USING (
  token_hash = nullif(current_setting('app.session_token_hash', true), '')
  OR tenant_id = app.current_tenant()
);
CREATE POLICY sessions_insert ON app.sessions FOR INSERT
  WITH CHECK (tenant_id = app.current_tenant() AND user_id = app.current_user_id());
CREATE POLICY sessions_update ON app.sessions FOR UPDATE
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());

-- Limite de tentativas: janela fixa por chave (e-mail com hash, IP).
CREATE TABLE app.login_throttle (
  key          text PRIMARY KEY CHECK (length(key) BETWEEN 3 AND 200),
  attempts     integer NOT NULL CHECK (attempts >= 0),
  window_start timestamptz NOT NULL
);
ALTER TABLE app.login_throttle ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.login_throttle FORCE ROW LEVEL SECURITY;
CREATE POLICY throttle_named ON app.login_throttle
  USING (key = ANY (string_to_array(nullif(current_setting('app.throttle_keys', true), ''), ',')))
  WITH CHECK (key = ANY (string_to_array(nullif(current_setting('app.throttle_keys', true), ''), ',')));

-- Login: o backend pode ler a identidade cujo e-mail ele nomeou na transação.
DROP POLICY users_read ON app.users;
CREATE POLICY users_read ON app.users FOR SELECT USING (
  id = app.current_user_id()
  OR email = nullif(current_setting('app.auth_email', true), '')
  OR id IN (SELECT m.user_id FROM app.memberships m WHERE m.tenant_id = app.current_tenant())
);

GRANT SELECT, INSERT, UPDATE ON app.sessions, app.login_throttle TO delivery_app;

-- +goose Down
DROP POLICY users_read ON app.users;
CREATE POLICY users_read ON app.users FOR SELECT USING (
  id = app.current_user_id()
  OR id IN (SELECT m.user_id FROM app.memberships m WHERE m.tenant_id = app.current_tenant())
);
DROP TABLE IF EXISTS app.login_throttle;
DROP TABLE IF EXISTS app.sessions;
