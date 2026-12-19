-- D-09 (decisão do dono, 2026-12-18): posição do entregador para o despachante ver quem
-- está na rua e para o replanejamento partir da posição real.
--   * só entre a saída para uma entrega e a última conclusão (o servidor confere);
--   * "ao vivo" é só a última posição (derivada deste trajeto, nunca guardada à parte);
--   * trajeto guardado 30 dias e apagado pelo comando purge-positions (papel migrator);
--   * desligado por padrão no servidor (DELIVERY_TRACKING_ENABLED): em produção só depois
--     da análise com advogado (LGPD).
-- A hora que vale é a do servidor (received_at), imposta pelo banco; a do aparelho fica só
-- como informação.

-- +goose Up
CREATE TABLE app.courier_positions (
  tenant_id   uuid NOT NULL DEFAULT app.current_tenant(),
  id          uuid NOT NULL DEFAULT gen_random_uuid(),
  courier_id  uuid NOT NULL,
  location    public.geography(Point, 4326) NOT NULL,
  accuracy_m  real NOT NULL CHECK (accuracy_m > 0 AND accuracy_m <= 5000),
  device_at   timestamptz,
  received_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id),
  UNIQUE (id),
  FOREIGN KEY (tenant_id, courier_id) REFERENCES app.couriers (tenant_id, id)
);
CREATE INDEX courier_positions_latest ON app.courier_positions (tenant_id, courier_id, received_at DESC);
CREATE INDEX courier_positions_age ON app.courier_positions (received_at);

-- +goose StatementBegin
CREATE FUNCTION app.courier_position_now() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  NEW.received_at := now();
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER courier_position_now BEFORE INSERT ON app.courier_positions
  FOR EACH ROW EXECUTE FUNCTION app.courier_position_now();

ALTER TABLE app.courier_positions ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.courier_positions FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON app.courier_positions
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());
GRANT SELECT, INSERT ON app.courier_positions TO delivery_app;

-- Retenção: o comando purge-positions apaga o que passou de 30 dias. A própria política
-- limita o que pode ser apagado, mesmo que o comando erre (mesmo padrão da 00005).
CREATE POLICY position_purge ON app.courier_positions
  FOR DELETE TO delivery_migrator
  USING (current_setting('app.position_purge', true) = 'on' AND received_at < now() - interval '30 days');
CREATE POLICY position_purge_read ON app.courier_positions
  FOR SELECT TO delivery_migrator
  USING (current_setting('app.position_purge', true) = 'on' AND received_at < now() - interval '30 days');

-- +goose Down
DROP TABLE app.courier_positions;
DROP FUNCTION app.courier_position_now();
