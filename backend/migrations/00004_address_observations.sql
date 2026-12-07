-- M2, parte 2a: ponto observado pelo entregador na porta do cliente (seção 13:
-- "sugestões de entregadores"), sem provedor de mapas.
-- Não é rastreamento: um único ponto, tirado só quando o entregador toca no botão,
-- ligado a uma entrega dele. Vira localização do endereço só depois de revisão humana.

-- +goose Up
CREATE TABLE app.address_observations (
  tenant_id    uuid NOT NULL DEFAULT app.current_tenant(),
  id           uuid NOT NULL DEFAULT gen_random_uuid(),
  address_id   uuid NOT NULL,
  delivery_id  uuid NOT NULL,
  observed_by  uuid NOT NULL,
  location     public.geography(Point, 4326) NOT NULL,
  accuracy_m   real NOT NULL CHECK (accuracy_m > 0 AND accuracy_m <= 1000),
  observed_at  timestamptz NOT NULL DEFAULT now(),
  status       text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','accepted','rejected')),
  reviewed_by  uuid,
  reviewed_at  timestamptz,
  review_note  text NOT NULL DEFAULT '' CHECK (length(review_note) <= 500),
  version      integer NOT NULL DEFAULT 1,
  PRIMARY KEY (tenant_id, id),
  UNIQUE (id),
  -- Um ponto por entrega: o reenvio do mesmo toque é idempotente; um segundo ponto é conflito.
  UNIQUE (tenant_id, delivery_id),
  FOREIGN KEY (tenant_id, address_id) REFERENCES app.customer_addresses (tenant_id, id),
  FOREIGN KEY (tenant_id, delivery_id) REFERENCES app.deliveries (tenant_id, id),
  CHECK ((status = 'pending') = (reviewed_at IS NULL))
);
CREATE INDEX address_observations_pending ON app.address_observations (tenant_id, observed_at) WHERE status = 'pending';
ALTER TABLE app.address_observations ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.address_observations FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON app.address_observations
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());
GRANT SELECT, INSERT, UPDATE ON app.address_observations TO delivery_app;

-- Precisão do GPS (metros) quando a localização do endereço veio de um ponto observado.
ALTER TABLE app.customer_addresses
  ADD COLUMN location_accuracy_m real CHECK (location_accuracy_m IS NULL OR location_accuracy_m > 0);

-- +goose Down
ALTER TABLE app.customer_addresses DROP COLUMN location_accuracy_m;
DROP TABLE app.address_observations;
