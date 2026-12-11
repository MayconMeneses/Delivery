-- M3, parte 1: ponto de saída do estabelecimento, propostas de rota e rotas aplicadas.
-- A proposta (route_plans) é um retrato; a rota vigente (routes) só nasce na aplicação validada.

-- +goose Up
CREATE TABLE app.establishment_locations (
  tenant_id        uuid PRIMARY KEY DEFAULT app.current_tenant() REFERENCES app.tenants (id),
  location         public.geography(Point, 4326) NOT NULL,
  return_to_origin boolean NOT NULL DEFAULT false,
  version          integer NOT NULL DEFAULT 1,
  updated_by       uuid NOT NULL,
  updated_at       timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE app.route_plans (
  tenant_id        uuid NOT NULL DEFAULT app.current_tenant() REFERENCES app.tenants (id),
  id               uuid NOT NULL,
  status           text NOT NULL CHECK (status IN ('proposed','failed','applied')),
  solver_status    text NOT NULL CHECK (solver_status IN
                     ('feasible','partial','timeout_no_solution','invalid_solution','engine_failed','no_courier','nothing_to_plan')),
  contract_version text NOT NULL,
  engine           text NOT NULL,
  engine_version   text NOT NULL,
  input            jsonb NOT NULL,
  solution         jsonb NOT NULL,
  created_by       uuid NOT NULL,
  created_at       timestamptz NOT NULL DEFAULT now(),
  applied_by       uuid,
  applied_at       timestamptz,
  PRIMARY KEY (tenant_id, id),
  UNIQUE (id),
  CHECK ((status = 'applied') = (applied_at IS NOT NULL))
);

-- Cada aplicação cria uma revisão nova da rota do entregador; a anterior fica como histórico.
CREATE TABLE app.routes (
  tenant_id     uuid NOT NULL DEFAULT app.current_tenant(),
  id            uuid NOT NULL DEFAULT gen_random_uuid(),
  plan_id       uuid NOT NULL,
  courier_id    uuid NOT NULL,
  revision      integer NOT NULL CHECK (revision > 0),
  status        text NOT NULL DEFAULT 'active' CHECK (status IN ('active','superseded')),
  distance_m    bigint NOT NULL CHECK (distance_m >= 0),
  duration_s    bigint NOT NULL CHECK (duration_s >= 0),
  created_at    timestamptz NOT NULL DEFAULT now(),
  superseded_at timestamptz,
  PRIMARY KEY (tenant_id, id),
  UNIQUE (tenant_id, courier_id, revision),
  FOREIGN KEY (tenant_id, plan_id) REFERENCES app.route_plans (tenant_id, id),
  FOREIGN KEY (tenant_id, courier_id) REFERENCES app.couriers (tenant_id, id),
  CHECK ((status = 'superseded') = (superseded_at IS NOT NULL))
);
CREATE UNIQUE INDEX routes_one_active ON app.routes (tenant_id, courier_id) WHERE status = 'active';

CREATE TABLE app.route_stops (
  tenant_id   uuid NOT NULL DEFAULT app.current_tenant(),
  route_id    uuid NOT NULL,
  position    integer NOT NULL CHECK (position > 0),
  delivery_id uuid NOT NULL,
  leg_m       bigint NOT NULL CHECK (leg_m >= 0),
  arrival_s   bigint NOT NULL CHECK (arrival_s >= 0),
  PRIMARY KEY (tenant_id, route_id, position),
  UNIQUE (tenant_id, route_id, delivery_id),
  FOREIGN KEY (tenant_id, route_id) REFERENCES app.routes (tenant_id, id),
  FOREIGN KEY (tenant_id, delivery_id) REFERENCES app.deliveries (tenant_id, id)
);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['establishment_locations','route_plans','routes','route_stops'] LOOP
    EXECUTE format('ALTER TABLE app.%I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE app.%I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON app.%I USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd
GRANT SELECT, INSERT, UPDATE ON app.establishment_locations, app.route_plans, app.routes TO delivery_app;
GRANT SELECT, INSERT ON app.route_stops TO delivery_app;

-- +goose Down
DROP TABLE app.route_stops, app.routes, app.route_plans, app.establishment_locations;
