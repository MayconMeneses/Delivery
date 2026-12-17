-- Caixa do entregador (M4, financeiro, parte 3b; dossiê D-07).
-- O gerente registra o dinheiro que o entregador entregou à loja. Um registro por entrega de
-- dinheiro, só inclusão. Nada de saldo guardado: dinheiro com o entregador = recebimentos em
-- dinheiro dele (já com estornos) menos o que ele entregou.
-- expected_cents é só o retrato do saldo no momento; diferença exige observação.

-- +goose Up
CREATE TABLE app.cash_handovers (
  tenant_id      uuid NOT NULL DEFAULT app.current_tenant(),
  id             uuid NOT NULL DEFAULT gen_random_uuid(),
  courier_id     uuid NOT NULL,
  amount_cents   bigint NOT NULL CHECK (amount_cents > 0 AND amount_cents <= 10000000),
  expected_cents bigint NOT NULL,
  note           text CHECK (note IS NULL OR length(note) <= 200),
  received_by    uuid NOT NULL,
  received_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id),
  UNIQUE (id),
  FOREIGN KEY (tenant_id, courier_id) REFERENCES app.couriers (tenant_id, id),
  FOREIGN KEY (tenant_id, received_by) REFERENCES app.memberships (tenant_id, user_id),
  CHECK (amount_cents = expected_cents OR length(btrim(coalesce(note, ''))) > 0)
);
CREATE INDEX cash_handovers_courier_idx ON app.cash_handovers (tenant_id, courier_id, received_at);

ALTER TABLE app.cash_handovers ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.cash_handovers FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON app.cash_handovers
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());
GRANT SELECT, INSERT ON app.cash_handovers TO delivery_app;

-- +goose Down
DROP TABLE IF EXISTS app.cash_handovers;
