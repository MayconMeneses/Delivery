-- Pagamento do entregador (M4, financeiro; decisão D-07 de 2026-12-18).
-- O sistema só calcula e mostra: não guarda saldo, não marca "pago", não paga ninguém.
--
-- Regras com vigência: cada nova regra vale a partir do momento em que foi gravada. A hora é
-- sempre a do servidor (o gatilho abaixo ignora qualquer valor enviado), então mudar a regra
-- nunca reprecifica uma entrega já concluída.
--
-- Ajustes: pagar uma viagem que não deu certo (entrega com insucesso), por decisão do gerente,
-- com motivo. Sem ajuste, a viagem não é paga. Correção só por estorno do ajuste.

-- +goose Up
CREATE TABLE app.courier_pay_rules (
  tenant_id          uuid NOT NULL DEFAULT app.current_tenant(),
  id                 uuid NOT NULL DEFAULT gen_random_uuid(),
  kind               text NOT NULL CHECK (kind IN ('none', 'per_delivery', 'daily_plus_per_delivery')),
  per_delivery_cents bigint NOT NULL DEFAULT 0 CHECK (per_delivery_cents BETWEEN 0 AND 100000),
  daily_cents        bigint NOT NULL DEFAULT 0 CHECK (daily_cents BETWEEN 0 AND 100000),
  effective_from     timestamptz NOT NULL DEFAULT now(),
  created_by         uuid NOT NULL,
  PRIMARY KEY (tenant_id, id),
  UNIQUE (id),
  FOREIGN KEY (tenant_id, created_by) REFERENCES app.memberships (tenant_id, user_id),
  CHECK (kind <> 'none' OR (per_delivery_cents = 0 AND daily_cents = 0)),
  CHECK (kind <> 'per_delivery' OR (per_delivery_cents > 0 AND daily_cents = 0)),
  CHECK (kind <> 'daily_plus_per_delivery' OR (per_delivery_cents > 0 AND daily_cents > 0))
);
CREATE INDEX courier_pay_rules_effective_idx ON app.courier_pay_rules (tenant_id, effective_from);

-- +goose StatementBegin
CREATE FUNCTION app.courier_pay_rule_now() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  NEW.effective_from := now();
  RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER courier_pay_rule_now BEFORE INSERT ON app.courier_pay_rules
  FOR EACH ROW EXECUTE FUNCTION app.courier_pay_rule_now();

CREATE TABLE app.courier_pay_adjustments (
  tenant_id    uuid NOT NULL DEFAULT app.current_tenant(),
  id           uuid NOT NULL DEFAULT gen_random_uuid(),
  delivery_id  uuid NOT NULL,
  courier_id   uuid NOT NULL,
  kind         text NOT NULL CHECK (kind IN ('trip_pay', 'reversal')),
  amount_cents bigint NOT NULL CHECK (amount_cents <> 0 AND amount_cents BETWEEN -100000 AND 100000),
  reverses_id  uuid,
  reason       text NOT NULL CHECK (length(btrim(reason)) BETWEEN 1 AND 200),
  recorded_by  uuid NOT NULL,
  recorded_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id),
  UNIQUE (id),
  UNIQUE (tenant_id, reverses_id), -- um estorno por ajuste
  FOREIGN KEY (tenant_id, delivery_id) REFERENCES app.deliveries (tenant_id, id),
  FOREIGN KEY (tenant_id, courier_id) REFERENCES app.couriers (tenant_id, id),
  FOREIGN KEY (tenant_id, reverses_id) REFERENCES app.courier_pay_adjustments (tenant_id, id),
  FOREIGN KEY (tenant_id, recorded_by) REFERENCES app.memberships (tenant_id, user_id),
  CHECK ((kind = 'trip_pay') = (amount_cents > 0)),
  CHECK ((kind = 'reversal') = (reverses_id IS NOT NULL))
);
-- Uma viagem paga uma vez só (contra pagamento em dobro).
CREATE UNIQUE INDEX courier_pay_adjustments_trip_once ON app.courier_pay_adjustments (tenant_id, delivery_id)
  WHERE kind = 'trip_pay';
CREATE INDEX courier_pay_adjustments_courier_idx ON app.courier_pay_adjustments (tenant_id, courier_id);

ALTER TABLE app.courier_pay_rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.courier_pay_rules FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON app.courier_pay_rules
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());
ALTER TABLE app.courier_pay_adjustments ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.courier_pay_adjustments FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON app.courier_pay_adjustments
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());
GRANT SELECT, INSERT ON app.courier_pay_rules, app.courier_pay_adjustments TO delivery_app;

-- +goose Down
DROP TABLE IF EXISTS app.courier_pay_adjustments;
DROP TABLE IF EXISTS app.courier_pay_rules;
DROP FUNCTION IF EXISTS app.courier_pay_rule_now();
