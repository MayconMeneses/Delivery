-- +goose Up
-- Pagamento do entregador: viagem com pagamento estornado pode ser paga de novo
-- (dono, 2026-12-18). Continua impossível ter dois pagamentos ativos da mesma viagem:
-- o primeiro pagamento não aponta para nada; cada novo pagamento aponta para o estorno
-- que o liberou, e cada estorno libera um pagamento só. Como cada pagamento tem no
-- máximo um estorno, há sempre no máximo um pagamento não estornado por viagem.
-- O banco também passa a exigir que o estorno seja de um pagamento da mesma viagem.

ALTER TABLE app.courier_pay_adjustments
  ADD COLUMN after_reversal_id uuid,
  ADD COLUMN after_kind text GENERATED ALWAYS AS (CASE WHEN after_reversal_id IS NOT NULL THEN 'reversal' END) STORED,
  ADD COLUMN reverses_kind text GENERATED ALWAYS AS (CASE WHEN reverses_id IS NOT NULL THEN 'trip_pay' END) STORED,
  ADD CONSTRAINT courier_pay_adjustments_after_only_pay CHECK (after_reversal_id IS NULL OR kind = 'trip_pay'),
  ADD CONSTRAINT courier_pay_adjustments_same_trip UNIQUE (tenant_id, id, delivery_id, kind);

ALTER TABLE app.courier_pay_adjustments
  ADD CONSTRAINT courier_pay_adjustments_reverses_pay FOREIGN KEY (tenant_id, reverses_id, delivery_id, reverses_kind)
    REFERENCES app.courier_pay_adjustments (tenant_id, id, delivery_id, kind),
  ADD CONSTRAINT courier_pay_adjustments_after_reversal FOREIGN KEY (tenant_id, after_reversal_id, delivery_id, after_kind)
    REFERENCES app.courier_pay_adjustments (tenant_id, id, delivery_id, kind);

DROP INDEX app.courier_pay_adjustments_trip_once;
CREATE UNIQUE INDEX courier_pay_adjustments_trip_once
  ON app.courier_pay_adjustments (tenant_id, delivery_id, after_reversal_id) NULLS NOT DISTINCT
  WHERE kind = 'trip_pay';

-- +goose Down
DROP INDEX app.courier_pay_adjustments_trip_once;
-- Volta a "uma vez só": apaga os pagamentos refeitos e os estornos deles (num comando só,
-- porque as referências entre eles são conferidas no fim do comando).
DELETE FROM app.courier_pay_adjustments
 WHERE after_reversal_id IS NOT NULL
    OR reverses_id IN (SELECT id FROM app.courier_pay_adjustments WHERE after_reversal_id IS NOT NULL);
CREATE UNIQUE INDEX courier_pay_adjustments_trip_once ON app.courier_pay_adjustments (tenant_id, delivery_id)
  WHERE kind = 'trip_pay';
ALTER TABLE app.courier_pay_adjustments
  DROP CONSTRAINT courier_pay_adjustments_after_reversal,
  DROP CONSTRAINT courier_pay_adjustments_reverses_pay,
  DROP CONSTRAINT courier_pay_adjustments_same_trip,
  DROP CONSTRAINT courier_pay_adjustments_after_only_pay,
  DROP COLUMN reverses_kind,
  DROP COLUMN after_kind,
  DROP COLUMN after_reversal_id;
