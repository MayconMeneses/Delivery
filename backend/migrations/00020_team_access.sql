-- D-14 (decisão do dono, 2026-12-24): login da equipe.
--   * a pessoa entra com e-mail ou celular; ao menos um dos dois;
--   * a senha é escolhida pela própria pessoa, num link de uso único que vale 24 horas;
--   * o código do link nunca é gravado; só o SHA-256 dele (hex), como na sessão;
--   * antes de existir tenant no contexto, o backend só enxerga a linha que ele nomeou na
--     transação (app.auth_phone, app.access_link_hash).

-- +goose Up
ALTER TABLE app.users
  ALTER COLUMN email DROP NOT NULL,
  -- 55 + DDD + celular (9 e mais 8 dígitos), só números: uma grafia por aparelho.
  ADD COLUMN phone text UNIQUE CHECK (phone ~ '^55[1-9][1-9]9[0-9]{8}$'),
  ADD CONSTRAINT users_login_present CHECK (email IS NOT NULL OR phone IS NOT NULL),
  -- Nulo = a pessoa ainda não escolheu a senha. O DEFAULT preenche quem já existia (um UPDATE aqui
  -- não veria linha nenhuma, por causa do FORCE RLS) e sai em seguida.
  ADD COLUMN password_set_at timestamptz DEFAULT now();
ALTER TABLE app.users ALTER COLUMN password_set_at DROP DEFAULT;

DROP POLICY users_read ON app.users;
CREATE POLICY users_read ON app.users FOR SELECT USING (
  id = app.current_user_id()
  OR email = nullif(current_setting('app.auth_email', true), '')
  OR phone = nullif(current_setting('app.auth_phone', true), '')
  OR id IN (SELECT m.user_id FROM app.memberships m WHERE m.tenant_id = app.current_tenant())
);

ALTER TABLE app.memberships ADD COLUMN version integer NOT NULL DEFAULT 1;

CREATE TABLE app.access_links (
  tenant_id  uuid NOT NULL DEFAULT app.current_tenant(),
  id         uuid NOT NULL DEFAULT gen_random_uuid(),
  user_id    uuid NOT NULL,
  code_hash  text NOT NULL UNIQUE CHECK (code_hash ~ '^[0-9a-f]{64}$'),
  created_by uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL DEFAULT now() + interval '24 hours',
  used_at    timestamptz,
  revoked_at timestamptz,
  PRIMARY KEY (tenant_id, id),
  UNIQUE (id),
  CHECK (expires_at > created_at AND expires_at <= created_at + interval '24 hours'),
  FOREIGN KEY (tenant_id, user_id) REFERENCES app.memberships (tenant_id, user_id),
  FOREIGN KEY (tenant_id, created_by) REFERENCES app.memberships (tenant_id, user_id)
);
-- No máximo um link pendente por pessoa: gerar outro cancela o anterior.
CREATE UNIQUE INDEX access_links_one_pending ON app.access_links (tenant_id, user_id)
  WHERE used_at IS NULL AND revoked_at IS NULL;

ALTER TABLE app.access_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.access_links FORCE ROW LEVEL SECURITY;
CREATE POLICY access_links_read ON app.access_links FOR SELECT USING (
  code_hash = nullif(current_setting('app.access_link_hash', true), '')
  OR tenant_id = app.current_tenant()
);
CREATE POLICY access_links_insert ON app.access_links FOR INSERT
  WITH CHECK (tenant_id = app.current_tenant() AND created_by = app.current_user_id());
CREATE POLICY access_links_update ON app.access_links FOR UPDATE
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());
GRANT SELECT, INSERT ON app.access_links TO delivery_app;
GRANT UPDATE (used_at, revoked_at) ON app.access_links TO delivery_app;

-- +goose Down
DROP TABLE app.access_links;
ALTER TABLE app.memberships DROP COLUMN version;
DROP POLICY users_read ON app.users;
CREATE POLICY users_read ON app.users FOR SELECT USING (
  id = app.current_user_id()
  OR email = nullif(current_setting('app.auth_email', true), '')
  OR id IN (SELECT m.user_id FROM app.memberships m WHERE m.tenant_id = app.current_tenant())
);
-- Falha de propósito se houver quem entre só com celular: voltar apagaria o login da pessoa.
ALTER TABLE app.users DROP COLUMN password_set_at, DROP CONSTRAINT users_login_present, DROP COLUMN phone,
  ALTER COLUMN email SET NOT NULL;
