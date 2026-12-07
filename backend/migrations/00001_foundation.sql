-- M1: fundação multi-tenant. Roda como delivery_migrator (dono das tabelas).
-- Regras (seção 10 da diretriz):
--   * tenant_id em toda tabela privada, com default vindo do contexto da transação;
--   * ENABLE + FORCE ROW LEVEL SECURITY (o dono também fica sujeito às políticas);
--   * sem contexto de tenant, app.current_tenant() é NULL e nenhuma linha passa;
--   * FKs compostas (tenant_id, id) impedem vínculo entre tenants mesmo com UUID global;
--   * dinheiro em centavos (bigint), nunca ponto flutuante.

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app.current_tenant() RETURNS uuid LANGUAGE sql STABLE AS $$
  SELECT nullif(current_setting('app.tenant_id', true), '')::uuid
$$;
CREATE FUNCTION app.current_user_id() RETURNS uuid LANGUAGE sql STABLE AS $$
  SELECT nullif(current_setting('app.user_id', true), '')::uuid
$$;
-- +goose StatementEnd

-- Tenants --------------------------------------------------------------------
CREATE TABLE app.tenants (
  id         uuid PRIMARY KEY,
  name       text NOT NULL CHECK (length(btrim(name)) > 0),
  timezone   text NOT NULL DEFAULT 'America/Sao_Paulo',
  created_at timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE app.tenants ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.tenants FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_self ON app.tenants
  USING (id = app.current_tenant()) WITH CHECK (id = app.current_tenant());

-- Usuários (identidade global) e vínculos de acesso por tenant ----------------
CREATE TABLE app.users (
  id            uuid PRIMARY KEY,
  email         text NOT NULL UNIQUE CHECK (email = lower(btrim(email)) AND email LIKE '%@%'),
  name          text NOT NULL CHECK (length(btrim(name)) > 0),
  password_hash text NOT NULL,
  created_at    timestamptz NOT NULL DEFAULT now(),
  disabled_at   timestamptz
);

CREATE TABLE app.memberships (
  tenant_id  uuid NOT NULL DEFAULT app.current_tenant() REFERENCES app.tenants(id),
  user_id    uuid NOT NULL REFERENCES app.users(id),
  role       text NOT NULL CHECK (role IN ('owner','manager','dispatcher','attendant','courier','auditor')),
  created_at timestamptz NOT NULL DEFAULT now(),
  revoked_at timestamptz,
  PRIMARY KEY (tenant_id, user_id)
);
ALTER TABLE app.memberships ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.memberships FORCE ROW LEVEL SECURITY;
CREATE POLICY membership_read ON app.memberships FOR SELECT
  USING (tenant_id = app.current_tenant() OR user_id = app.current_user_id());
CREATE POLICY membership_write ON app.memberships FOR INSERT
  WITH CHECK (tenant_id = app.current_tenant());
CREATE POLICY membership_update ON app.memberships FOR UPDATE
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());

ALTER TABLE app.users ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.users FORCE ROW LEVEL SECURITY;
-- Leitura: o próprio usuário, ou membros do tenant corrente.
CREATE POLICY users_read ON app.users FOR SELECT USING (
  id = app.current_user_id()
  OR id IN (SELECT m.user_id FROM app.memberships m WHERE m.tenant_id = app.current_tenant())
);
-- Criação de identidade (convite/cadastro) é feita pelo backend, que valida o fluxo.
CREATE POLICY users_insert ON app.users FOR INSERT WITH CHECK (true);
CREATE POLICY users_update ON app.users FOR UPDATE
  USING (id = app.current_user_id()) WITH CHECK (id = app.current_user_id());

-- Clientes e endereços --------------------------------------------------------
CREATE TABLE app.customers (
  tenant_id  uuid NOT NULL DEFAULT app.current_tenant() REFERENCES app.tenants(id),
  id         uuid NOT NULL DEFAULT gen_random_uuid(),
  name       text NOT NULL CHECK (length(btrim(name)) > 0),
  phone      text NOT NULL DEFAULT '',
  notes      text NOT NULL DEFAULT '',
  version    integer NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id),
  UNIQUE (id)
);
CREATE INDEX customers_phone_idx ON app.customers (tenant_id, phone);

CREATE TABLE app.customer_addresses (
  tenant_id   uuid NOT NULL DEFAULT app.current_tenant(),
  id          uuid NOT NULL DEFAULT gen_random_uuid(),
  customer_id uuid NOT NULL,
  label       text NOT NULL DEFAULT '',
  street      text NOT NULL CHECK (length(btrim(street)) > 0),
  number      text NOT NULL DEFAULT '',
  complement  text NOT NULL DEFAULT '',
  district    text NOT NULL DEFAULT '',
  city        text NOT NULL CHECK (length(btrim(city)) > 0),
  state       text NOT NULL DEFAULT '',
  postal_code text NOT NULL DEFAULT '',
  reference   text NOT NULL DEFAULT '',
  location    public.geography(Point, 4326),
  source      text NOT NULL DEFAULT 'manual' CHECK (source IN ('manual')),
  quality     text NOT NULL CHECK (quality IN ('confirmed_manual','approximate','unverified')),
  version     integer NOT NULL DEFAULT 1,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  archived_at timestamptz,
  PRIMARY KEY (tenant_id, id),
  UNIQUE (id),
  FOREIGN KEY (tenant_id, customer_id) REFERENCES app.customers (tenant_id, id),
  CHECK ((location IS NULL) = (quality = 'unverified'))
);

-- Entregadores -----------------------------------------------------------------
CREATE TABLE app.couriers (
  tenant_id  uuid NOT NULL DEFAULT app.current_tenant(),
  id         uuid NOT NULL DEFAULT gen_random_uuid(),
  user_id    uuid,
  name       text NOT NULL CHECK (length(btrim(name)) > 0),
  phone      text NOT NULL DEFAULT '',
  vehicle    text NOT NULL DEFAULT 'motorcycle' CHECK (vehicle IN ('motorcycle','bicycle','car','on_foot','other')),
  status     text NOT NULL DEFAULT 'offline' CHECK (status IN ('offline','available','inactive')),
  version    integer NOT NULL DEFAULT 1,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id),
  UNIQUE (id),
  UNIQUE (tenant_id, user_id),
  FOREIGN KEY (tenant_id) REFERENCES app.tenants (id),
  FOREIGN KEY (tenant_id, user_id) REFERENCES app.memberships (tenant_id, user_id)
);

-- Pedidos ------------------------------------------------------------------------
-- O endereço é copiado (snapshot) no pedido: mudança cadastral posterior não o altera (invariante 8).
CREATE TABLE app.orders (
  tenant_id          uuid NOT NULL DEFAULT app.current_tenant(),
  id                 uuid NOT NULL DEFAULT gen_random_uuid(),
  customer_id        uuid NOT NULL,
  status             text NOT NULL DEFAULT 'received'
                     CHECK (status IN ('received','preparing','ready','out_for_delivery','delivered','delivery_failed','cancelled')),
  subtotal_cents     bigint NOT NULL CHECK (subtotal_cents >= 0),
  delivery_fee_cents bigint NOT NULL DEFAULT 0 CHECK (delivery_fee_cents >= 0),
  total_cents        bigint NOT NULL,
  currency           text NOT NULL DEFAULT 'BRL' CHECK (currency = 'BRL'),
  payment_method     text NOT NULL CHECK (payment_method IN ('cash','card_on_delivery','pix','prepaid')),
  payment_status     text NOT NULL DEFAULT 'pending' CHECK (payment_status IN ('pending','paid')),
  priority           smallint NOT NULL DEFAULT 0 CHECK (priority BETWEEN 0 AND 2),
  notes              text NOT NULL DEFAULT '',
  -- snapshot do endereço
  addr_source_id     uuid NOT NULL,
  addr_street        text NOT NULL,
  addr_number        text NOT NULL,
  addr_complement    text NOT NULL,
  addr_district      text NOT NULL,
  addr_city          text NOT NULL,
  addr_state         text NOT NULL,
  addr_postal_code   text NOT NULL,
  addr_reference     text NOT NULL,
  addr_location      public.geography(Point, 4326),
  addr_source        text NOT NULL,
  addr_quality       text NOT NULL,
  ready_at           timestamptz,
  cancelled_at       timestamptz,
  cancel_reason      text,
  version            integer NOT NULL DEFAULT 1,
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id),
  UNIQUE (id),
  CHECK (total_cents = subtotal_cents + delivery_fee_cents),
  CHECK ((status = 'cancelled') = (cancelled_at IS NOT NULL)),
  FOREIGN KEY (tenant_id, customer_id) REFERENCES app.customers (tenant_id, id),
  FOREIGN KEY (tenant_id, addr_source_id) REFERENCES app.customer_addresses (tenant_id, id)
);
CREATE INDEX orders_status_idx ON app.orders (tenant_id, status, created_at);

CREATE TABLE app.order_items (
  tenant_id        uuid NOT NULL DEFAULT app.current_tenant(),
  id               uuid NOT NULL DEFAULT gen_random_uuid(),
  order_id         uuid NOT NULL,
  position         smallint NOT NULL,
  description      text NOT NULL CHECK (length(btrim(description)) > 0),
  quantity         integer NOT NULL CHECK (quantity > 0),
  unit_price_cents bigint NOT NULL CHECK (unit_price_cents >= 0),
  PRIMARY KEY (tenant_id, id),
  UNIQUE (tenant_id, order_id, position),
  FOREIGN KEY (tenant_id, order_id) REFERENCES app.orders (tenant_id, id)
);

-- Entregas e atribuições ---------------------------------------------------------------
CREATE TABLE app.deliveries (
  tenant_id     uuid NOT NULL DEFAULT app.current_tenant(),
  id            uuid NOT NULL DEFAULT gen_random_uuid(),
  order_id      uuid NOT NULL,
  status        text NOT NULL DEFAULT 'pending'
                CHECK (status IN ('pending','assigned','picked_up','in_transit','delivered','failed','cancelled')),
  courier_id    uuid,
  failure_reason text,
  assigned_at   timestamptz,
  picked_up_at  timestamptz,
  departed_at   timestamptz,
  finished_at   timestamptz,
  version       integer NOT NULL DEFAULT 1,
  created_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id),
  UNIQUE (id),
  UNIQUE (tenant_id, order_id),
  FOREIGN KEY (tenant_id, order_id) REFERENCES app.orders (tenant_id, id),
  FOREIGN KEY (tenant_id, courier_id) REFERENCES app.couriers (tenant_id, id),
  CHECK ((status IN ('pending','cancelled')) OR courier_id IS NOT NULL)
);
CREATE INDEX deliveries_courier_idx ON app.deliveries (tenant_id, courier_id, status);

-- Histórico de atribuições. Invariante 2: no máximo uma atribuição ativa por entrega.
CREATE TABLE app.delivery_assignments (
  tenant_id   uuid NOT NULL DEFAULT app.current_tenant(),
  id          uuid NOT NULL DEFAULT gen_random_uuid(),
  delivery_id uuid NOT NULL,
  courier_id  uuid NOT NULL,
  assigned_by uuid,
  assigned_at timestamptz NOT NULL DEFAULT now(),
  ended_at    timestamptz,
  end_reason  text CHECK (end_reason IN ('reassigned','unassigned','cancelled','completed','failed')),
  PRIMARY KEY (tenant_id, id),
  FOREIGN KEY (tenant_id, delivery_id) REFERENCES app.deliveries (tenant_id, id),
  FOREIGN KEY (tenant_id, courier_id) REFERENCES app.couriers (tenant_id, id),
  CHECK ((ended_at IS NULL) = (end_reason IS NULL))
);
CREATE UNIQUE INDEX delivery_assignments_one_active
  ON app.delivery_assignments (tenant_id, delivery_id) WHERE ended_at IS NULL;

-- Idempotência -------------------------------------------------------------------------------
CREATE TABLE app.idempotency_keys (
  tenant_id     uuid NOT NULL DEFAULT app.current_tenant(),
  actor_user_id uuid NOT NULL,
  key           text NOT NULL CHECK (length(key) BETWEEN 8 AND 200),
  operation     text NOT NULL,
  request_hash  text NOT NULL,
  response      jsonb,
  created_at    timestamptz NOT NULL DEFAULT now(),
  expires_at    timestamptz NOT NULL DEFAULT now() + interval '24 hours',
  PRIMARY KEY (tenant_id, actor_user_id, key),
  FOREIGN KEY (tenant_id) REFERENCES app.tenants (id)
);

-- Auditoria (somente inserção para a aplicação) ---------------------------------------------
CREATE TABLE app.audit_log (
  tenant_id     uuid NOT NULL DEFAULT app.current_tenant() REFERENCES app.tenants(id),
  id            bigint GENERATED ALWAYS AS IDENTITY,
  actor_user_id uuid,
  action        text NOT NULL,
  entity        text NOT NULL,
  entity_id     uuid,
  before        jsonb,
  after         jsonb,
  at            timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id)
);

-- RLS padrão das tabelas privadas ------------------------------------------------------------
-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['customers','customer_addresses','couriers','orders','order_items',
                           'deliveries','delivery_assignments','idempotency_keys','audit_log'] LOOP
    EXECUTE format('ALTER TABLE app.%I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE app.%I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY tenant_isolation ON app.%I USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant())', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- Permissões do papel da aplicação (sem DELETE: cancelar não apaga histórico) ----------------
GRANT SELECT, INSERT ON app.tenants TO delivery_app;
GRANT SELECT, INSERT, UPDATE ON app.users, app.memberships, app.customers, app.customer_addresses,
  app.couriers, app.orders, app.deliveries, app.delivery_assignments, app.idempotency_keys TO delivery_app;
GRANT SELECT, INSERT ON app.order_items TO delivery_app;
GRANT SELECT, INSERT ON app.audit_log TO delivery_app;

-- +goose Down
DROP TABLE IF EXISTS app.audit_log, app.idempotency_keys, app.delivery_assignments, app.deliveries,
  app.order_items, app.orders, app.couriers, app.customer_addresses, app.customers,
  app.memberships, app.users, app.tenants;
DROP FUNCTION IF EXISTS app.current_tenant(), app.current_user_id();
