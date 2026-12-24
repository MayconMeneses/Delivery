-- Sugestão da taxa de entrega por bairro ou localidade (decisão D-13 de 2026-12-24).
-- O sistema só sugere: vale o valor gravado no pedido. Mudar a tabela não muda pedido já feito.

-- +goose Up
CREATE TABLE app.delivery_fees (
  tenant_id  uuid NOT NULL DEFAULT app.current_tenant(),
  id         uuid NOT NULL DEFAULT gen_random_uuid(),
  place      text NOT NULL CHECK (length(place) BETWEEN 1 AND 80),
  city       text NOT NULL CHECK (length(city) BETWEEN 1 AND 80),
  -- Comparação sem acento, maiúscula nem pontuação: "Betânia" e "betania" são o mesmo lugar.
  place_norm text GENERATED ALWAYS AS (app.lai_norm(place)) STORED CHECK (place_norm <> ''),
  city_norm  text GENERATED ALWAYS AS (app.lai_norm(city)) STORED CHECK (city_norm <> ''),
  fee_cents  bigint NOT NULL CHECK (fee_cents BETWEEN 0 AND 100000),
  version    integer NOT NULL DEFAULT 1,
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id),
  UNIQUE (id),
  UNIQUE (tenant_id, city_norm, place_norm),
  FOREIGN KEY (tenant_id) REFERENCES app.tenants (id)
);
ALTER TABLE app.delivery_fees ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.delivery_fees FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON app.delivery_fees
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());

-- Só o preço muda; trocar o lugar é remover e criar outro (o histórico fica na auditoria).
GRANT SELECT, INSERT, DELETE ON app.delivery_fees TO delivery_app;
GRANT UPDATE (fee_cents, version, updated_at) ON app.delivery_fees TO delivery_app;

-- O que o sistema sugeriu quando o pedido foi criado; nulo = não havia preço para o lugar.
ALTER TABLE app.orders ADD COLUMN suggested_fee_cents bigint CHECK (suggested_fee_cents >= 0);

-- +goose Down
ALTER TABLE app.orders DROP COLUMN suggested_fee_cents;
DROP TABLE app.delivery_fees;
