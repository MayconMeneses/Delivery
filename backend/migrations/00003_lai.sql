-- M2, parte 1: Local Address Intelligence (LAI) inicial, sem provedor externo.
-- Regras (seção 13 da diretriz):
--   * base de referência (localidades, logradouros, apelidos) é GLOBAL e não tem dado pessoal;
--     a aplicação só lê (sem INSERT/UPDATE/DELETE para delivery_app);
--   * correções de cada estabelecimento são PRIVADAS (tenant_id + RLS forçado) e nunca
--     são promovidas à base global automaticamente;
--   * texto original e texto normalizado ficam em colunas separadas;
--   * qualidade é categórica; não há percentual de confiança sem critério documentado.

-- +goose Up
CREATE EXTENSION IF NOT EXISTS unaccent WITH SCHEMA public;
CREATE EXTENSION IF NOT EXISTS pg_trgm WITH SCHEMA public;

-- +goose StatementBegin
-- Normalização usada no índice e na busca (uma única definição).
-- Minúsculas, sem acento, sem pontuação e com abreviações comuns expandidas.
-- IMMUTABLE é seguro aqui porque o dicionário é fixado explicitamente.
CREATE FUNCTION app.lai_norm(t text) RETURNS text
LANGUAGE sql IMMUTABLE PARALLEL SAFE STRICT AS $$
  SELECT btrim(regexp_replace(
    regexp_replace(regexp_replace(regexp_replace(regexp_replace(regexp_replace(
    regexp_replace(regexp_replace(regexp_replace(regexp_replace(regexp_replace(
    regexp_replace(regexp_replace(regexp_replace(
      regexp_replace(lower(public.unaccent('public.unaccent'::regdictionary, t)), '[^a-z0-9]+', ' ', 'g'),
      '\m(r)\M', 'rua', 'g'),
      '\m(av|avn)\M', 'avenida', 'g'),
      '\m(tv|trav)\M', 'travessa', 'g'),
      '\m(al)\M', 'alameda', 'g'),
      '\m(est|estr)\M', 'estrada', 'g'),
      '\m(pc|pca)\M', 'praca', 'g'),
      '\m(rod)\M', 'rodovia', 'g'),
      '\m(vl)\M', 'vila', 'g'),
      '\m(jd|jdm)\M', 'jardim', 'g'),
      '\m(pq)\M', 'parque', 'g'),
      '\m(sta)\M', 'santa', 'g'),
      '\m(sto)\M', 'santo', 'g'),
      '\m(dr)\M', 'doutor', 'g'),
    '\s+', ' ', 'g'))
$$;
-- +goose StatementEnd

-- Base global de referência -----------------------------------------------------
CREATE TABLE app.lai_localities (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  kind       text NOT NULL CHECK (kind IN ('state','city','district','community','rural_locality')),
  name       text NOT NULL CHECK (length(btrim(name)) > 0),
  name_norm  text GENERATED ALWAYS AS (app.lai_norm(name)) STORED,
  parent_id  uuid REFERENCES app.lai_localities(id),
  state_code text NOT NULL DEFAULT '' CHECK (state_code = '' OR state_code ~ '^[A-Z]{2}$'),
  center     public.geography(Point, 4326),
  -- Proveniência: de onde veio, quando e sob qual licença (direito de uso).
  source     text NOT NULL CHECK (source IN ('internal_curated','fictitious_seed','import')),
  source_ref text NOT NULL DEFAULT '',
  license    text NOT NULL CHECK (length(btrim(license)) > 0),
  created_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX lai_localities_trgm ON app.lai_localities USING gin (name_norm public.gin_trgm_ops);
CREATE INDEX lai_localities_parent ON app.lai_localities (parent_id);

CREATE TABLE app.lai_streets (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  city_id     uuid NOT NULL REFERENCES app.lai_localities(id),
  district_id uuid REFERENCES app.lai_localities(id),
  name        text NOT NULL CHECK (length(btrim(name)) > 0),
  name_norm   text GENERATED ALWAYS AS (app.lai_norm(name)) STORED,
  postal_code text NOT NULL DEFAULT '',
  -- Ponto representativo do logradouro: precisão de "rua", nunca de porta.
  center      public.geography(Point, 4326),
  source      text NOT NULL CHECK (source IN ('internal_curated','fictitious_seed','import')),
  source_ref  text NOT NULL DEFAULT '',
  license     text NOT NULL CHECK (length(btrim(license)) > 0),
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX lai_streets_trgm ON app.lai_streets USING gin (name_norm public.gin_trgm_ops);
CREATE INDEX lai_streets_city ON app.lai_streets (city_id);

-- Nomes populares, antigos, abreviados ou com erro frequente.
CREATE TABLE app.lai_aliases (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  street_id   uuid REFERENCES app.lai_streets(id),
  locality_id uuid REFERENCES app.lai_localities(id),
  alias       text NOT NULL CHECK (length(btrim(alias)) > 0),
  alias_norm  text GENERATED ALWAYS AS (app.lai_norm(alias)) STORED,
  kind        text NOT NULL CHECK (kind IN ('popular','old_name','abbreviation','misspelling')),
  source      text NOT NULL CHECK (source IN ('internal_curated','fictitious_seed','import')),
  license     text NOT NULL CHECK (length(btrim(license)) > 0),
  created_at  timestamptz NOT NULL DEFAULT now(),
  CHECK ((street_id IS NULL) <> (locality_id IS NULL))
);
CREATE INDEX lai_aliases_trgm ON app.lai_aliases USING gin (alias_norm public.gin_trgm_ops);

-- Correções privadas do estabelecimento -------------------------------------------
-- Ex.: "condomínio do lago" fica neste ponto. Vale só para o tenant que registrou.
CREATE TABLE app.lai_corrections (
  tenant_id   uuid NOT NULL DEFAULT app.current_tenant() REFERENCES app.tenants(id),
  id          uuid NOT NULL DEFAULT gen_random_uuid(),
  kind        text NOT NULL DEFAULT 'private_correction' CHECK (kind IN ('private_correction','courier_suggestion')),
  text        text NOT NULL CHECK (length(btrim(text)) > 0 AND length(text) <= 200),
  text_norm   text GENERATED ALWAYS AS (app.lai_norm(text)) STORED,
  street_id   uuid REFERENCES app.lai_streets(id),
  locality_id uuid REFERENCES app.lai_localities(id),
  location    public.geography(Point, 4326) NOT NULL,
  note        text NOT NULL DEFAULT '' CHECK (length(note) <= 500),
  created_by  uuid NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  retired_at  timestamptz,
  PRIMARY KEY (tenant_id, id),
  UNIQUE (id),
  -- Toda correção fica presa a uma rua ou localidade conhecida (cidade/UF vêm dela).
  CHECK (street_id IS NOT NULL OR locality_id IS NOT NULL)
);
CREATE INDEX lai_corrections_trgm ON app.lai_corrections USING gin (text_norm public.gin_trgm_ops);
ALTER TABLE app.lai_corrections ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.lai_corrections FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON app.lai_corrections
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());

-- Proveniência no endereço do cliente --------------------------------------------
ALTER TABLE app.customer_addresses DROP CONSTRAINT customer_addresses_source_check;
ALTER TABLE app.customer_addresses ADD CONSTRAINT customer_addresses_source_check
  CHECK (source IN ('manual','lai','correction','provider'));
ALTER TABLE app.customer_addresses
  ADD COLUMN source_ref text NOT NULL DEFAULT '',
  -- Precisão espacial do ponto sugerido: 'street' = algum ponto da rua, 'locality' = bairro/localidade,
  -- 'point' = ponto marcado por uma pessoa do estabelecimento, 'unknown' = sem informação.
  ADD COLUMN precision text NOT NULL DEFAULT 'unknown' CHECK (precision IN ('point','street','locality','unknown')),
  ADD COLUMN located_at timestamptz;

-- Tabelas globais: RLS forçado com política só de leitura. Sem política de escrita,
-- nenhum INSERT/UPDATE/DELETE passa mesmo que alguém conceda o privilégio por engano.
-- FORCE vale também para o dono, então a carga da base usa a política lai_load:
-- só o papel delivery_migrator, e só na sessão marcada com app.lai_loader = 'on'.
ALTER TABLE app.lai_localities ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.lai_localities FORCE ROW LEVEL SECURITY;
ALTER TABLE app.lai_streets ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.lai_streets FORCE ROW LEVEL SECURITY;
ALTER TABLE app.lai_aliases ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.lai_aliases FORCE ROW LEVEL SECURITY;
CREATE POLICY lai_read ON app.lai_localities FOR SELECT USING (true);
CREATE POLICY lai_read ON app.lai_streets FOR SELECT USING (true);
CREATE POLICY lai_read ON app.lai_aliases FOR SELECT USING (true);
CREATE POLICY lai_load ON app.lai_localities FOR INSERT TO delivery_migrator
  WITH CHECK (current_setting('app.lai_loader', true) = 'on');
CREATE POLICY lai_load ON app.lai_streets FOR INSERT TO delivery_migrator
  WITH CHECK (current_setting('app.lai_loader', true) = 'on');
CREATE POLICY lai_load ON app.lai_aliases FOR INSERT TO delivery_migrator
  WITH CHECK (current_setting('app.lai_loader', true) = 'on');

GRANT SELECT ON app.lai_localities, app.lai_streets, app.lai_aliases TO delivery_app;
GRANT SELECT, INSERT, UPDATE ON app.lai_corrections TO delivery_app;
GRANT EXECUTE ON FUNCTION app.lai_norm(text) TO delivery_app;

-- +goose Down
REVOKE ALL ON app.lai_localities, app.lai_streets, app.lai_aliases, app.lai_corrections FROM delivery_app;
ALTER TABLE app.customer_addresses DROP COLUMN located_at, DROP COLUMN precision, DROP COLUMN source_ref;
ALTER TABLE app.customer_addresses DROP CONSTRAINT customer_addresses_source_check;
ALTER TABLE app.customer_addresses ADD CONSTRAINT customer_addresses_source_check CHECK (source IN ('manual'));
DROP TABLE app.lai_corrections;
DROP TABLE app.lai_aliases;
DROP TABLE app.lai_streets;
DROP TABLE app.lai_localities;
DROP FUNCTION app.lai_norm(text);
