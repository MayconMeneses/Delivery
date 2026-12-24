-- D-12 (decisão do dono, 2026-12-24): link para o cliente acompanhar o pedido, sem login.
--   * o código do link nunca é gravado; só o SHA-256 dele (hex), como na sessão;
--   * vale no máximo 48 horas e até 2 horas depois de entregue ou cancelado (a segunda regra é
--     conferida na leitura, em internal/orderlinks: o pedido não precisa saber que há links);
--   * um pedido pode ter mais de um link ativo; cancelar derruba todos;
--   * antes de existir tenant no contexto, o backend só enxerga a linha cujo hash ele nomeou
--     na transação (app.order_link_hash), como em app.sessions.

-- +goose Up
CREATE TABLE app.order_links (
  tenant_id  uuid NOT NULL DEFAULT app.current_tenant(),
  id         uuid NOT NULL DEFAULT gen_random_uuid(),
  order_id   uuid NOT NULL,
  code_hash  text NOT NULL UNIQUE CHECK (code_hash ~ '^[0-9a-f]{64}$'),
  created_by uuid NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  expires_at timestamptz NOT NULL DEFAULT now() + interval '48 hours',
  revoked_at timestamptz,
  revoked_by uuid,
  PRIMARY KEY (tenant_id, id),
  UNIQUE (id),
  CHECK (expires_at > created_at AND expires_at <= created_at + interval '48 hours'),
  CHECK ((revoked_at IS NULL) = (revoked_by IS NULL)),
  FOREIGN KEY (tenant_id, order_id) REFERENCES app.orders (tenant_id, id),
  FOREIGN KEY (tenant_id, created_by) REFERENCES app.memberships (tenant_id, user_id),
  FOREIGN KEY (tenant_id, revoked_by) REFERENCES app.memberships (tenant_id, user_id)
);
CREATE INDEX order_links_active ON app.order_links (tenant_id, order_id) WHERE revoked_at IS NULL;

ALTER TABLE app.order_links ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.order_links FORCE ROW LEVEL SECURITY;
CREATE POLICY order_links_read ON app.order_links FOR SELECT USING (
  code_hash = nullif(current_setting('app.order_link_hash', true), '')
  OR tenant_id = app.current_tenant()
);
CREATE POLICY order_links_insert ON app.order_links FOR INSERT
  WITH CHECK (tenant_id = app.current_tenant() AND created_by = app.current_user_id());
CREATE POLICY order_links_update ON app.order_links FOR UPDATE
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());

-- Só o cancelamento altera um link; validade, pedido e código não mudam depois de criados.
GRANT SELECT, INSERT ON app.order_links TO delivery_app;
GRANT UPDATE (revoked_at, revoked_by) ON app.order_links TO delivery_app;

-- +goose Down
DROP TABLE app.order_links;
