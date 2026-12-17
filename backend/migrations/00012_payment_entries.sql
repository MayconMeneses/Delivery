-- Recebimentos e estornos (M4, financeiro; diretriz §12, dossiê D-07).
-- O sistema registra o que foi recebido; não guarda nem processa dinheiro (§2).
-- Lançamento confirmado não se edita nem se apaga: corrige-se com estorno, que aponta
-- para o original (invariante 6). A aplicação só tem SELECT e INSERT.
-- "Recebido" de um pedido = soma dos lançamentos dele; payment_status do pedido continua
-- sendo a situação declarada na criação.

-- +goose Up
CREATE TABLE app.payment_entries (
  tenant_id      uuid NOT NULL DEFAULT app.current_tenant(),
  id             uuid NOT NULL DEFAULT gen_random_uuid(),
  order_id       uuid NOT NULL,
  delivery_id    uuid,
  courier_id     uuid,          -- dinheiro na mão deste entregador (caixa do entregador)
  kind           text NOT NULL CHECK (kind IN ('receipt', 'reversal')),
  method         text NOT NULL CHECK (method IN ('cash', 'card', 'pix')),
  amount_cents   bigint NOT NULL CHECK (amount_cents <> 0 AND amount_cents BETWEEN -10000000 AND 10000000),
  tendered_cents bigint,        -- quanto o cliente deu em dinheiro (troco = tendered - amount)
  reverses_id    uuid,
  reason         text CHECK (reason IS NULL OR length(reason) <= 200),
  recorded_by    uuid NOT NULL,
  recorded_at    timestamptz NOT NULL DEFAULT now(),
  device_at      timestamptz,   -- hora do aparelho do entregador; só informativa
  PRIMARY KEY (tenant_id, id),
  UNIQUE (id),
  UNIQUE (tenant_id, reverses_id), -- um estorno por lançamento
  FOREIGN KEY (tenant_id, order_id) REFERENCES app.orders (tenant_id, id),
  FOREIGN KEY (tenant_id, delivery_id) REFERENCES app.deliveries (tenant_id, id),
  FOREIGN KEY (tenant_id, courier_id) REFERENCES app.couriers (tenant_id, id),
  FOREIGN KEY (tenant_id, reverses_id) REFERENCES app.payment_entries (tenant_id, id),
  FOREIGN KEY (tenant_id, recorded_by) REFERENCES app.memberships (tenant_id, user_id),
  CHECK ((kind = 'receipt') = (amount_cents > 0)),
  CHECK ((kind = 'reversal') = (reverses_id IS NOT NULL)),
  CHECK (kind = 'receipt' OR length(btrim(coalesce(reason, ''))) > 0),
  CHECK (tendered_cents IS NULL OR (kind = 'receipt' AND method = 'cash'
                                    AND tendered_cents >= amount_cents AND tendered_cents <= 10000000))
);
CREATE INDEX payment_entries_order_idx ON app.payment_entries (tenant_id, order_id);
CREATE INDEX payment_entries_courier_idx ON app.payment_entries (tenant_id, courier_id, recorded_at)
  WHERE courier_id IS NOT NULL;
CREATE INDEX payment_entries_day_idx ON app.payment_entries (tenant_id, recorded_at);

ALTER TABLE app.payment_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.payment_entries FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON app.payment_entries
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());
GRANT SELECT, INSERT ON app.payment_entries TO delivery_app;

-- Avisos em tempo real: recebimentos e entregas de dinheiro também atualizam as telas.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app.notify_live_event() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  couriers text[];
  order_courier text;
BEGIN
  IF NEW.entity NOT IN ('order', 'delivery', 'courier', 'route', 'route_plan', 'customer',
                        'customer_address', 'address_observation', 'payment', 'cash_handover') THEN
    RETURN NULL;
  END IF;
  IF NEW.entity = 'order' AND NEW.entity_id IS NOT NULL THEN
    SELECT courier_id::text INTO order_courier FROM app.deliveries WHERE order_id = NEW.entity_id;
  END IF;
  SELECT coalesce(array_agg(DISTINCT c), '{}') INTO couriers
    FROM unnest(ARRAY[NEW.before ->> 'courier_id', NEW.after ->> 'courier_id', order_courier]) AS c
   WHERE c IS NOT NULL;
  PERFORM pg_notify('delivery_events', json_build_object(
    'v', 1, 'id', NEW.id, 'tenant', NEW.tenant_id, 'type', NEW.action, 'entity', NEW.entity,
    'entity_id', NEW.entity_id, 'couriers', couriers, 'at', NEW.at)::text);
  RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app.notify_live_event() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  couriers text[];
  order_courier text;
BEGIN
  IF NEW.entity NOT IN ('order', 'delivery', 'courier', 'route', 'route_plan', 'customer',
                        'customer_address', 'address_observation') THEN
    RETURN NULL;
  END IF;
  IF NEW.entity = 'order' AND NEW.entity_id IS NOT NULL THEN
    SELECT courier_id::text INTO order_courier FROM app.deliveries WHERE order_id = NEW.entity_id;
  END IF;
  SELECT coalesce(array_agg(DISTINCT c), '{}') INTO couriers
    FROM unnest(ARRAY[NEW.before ->> 'courier_id', NEW.after ->> 'courier_id', order_courier]) AS c
   WHERE c IS NOT NULL;
  PERFORM pg_notify('delivery_events', json_build_object(
    'v', 1, 'id', NEW.id, 'tenant', NEW.tenant_id, 'type', NEW.action, 'entity', NEW.entity,
    'entity_id', NEW.entity_id, 'couriers', couriers, 'at', NEW.at)::text);
  RETURN NULL;
END
$$;
-- +goose StatementEnd
DROP TABLE IF EXISTS app.payment_entries;
