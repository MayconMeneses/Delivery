-- Executado uma única vez pelo superusuário do container, na criação do volume.
-- Papéis separados (seção 10 da diretriz):
--   delivery_admin    superusuário, só bootstrap. A aplicação nunca usa.
--   delivery_migrator dono do schema e das tabelas. Roda migrations.
--   delivery_app      papel da aplicação: sem superusuário, sem BYPASSRLS, não é dono de nada.
-- Senhas fictícias de desenvolvimento.

CREATE ROLE delivery_migrator LOGIN PASSWORD 'dev_migrator_pw' NOSUPERUSER NOCREATEROLE NOBYPASSRLS;
CREATE ROLE delivery_app      LOGIN PASSWORD 'dev_app_pw'      NOSUPERUSER NOCREATEROLE NOCREATEDB NOBYPASSRLS;

ALTER ROLE delivery_migrator SET search_path = app, public;
ALTER ROLE delivery_app      SET search_path = app, public;

CREATE DATABASE delivery      OWNER delivery_migrator;
CREATE DATABASE delivery_test OWNER delivery_migrator;

\connect delivery
CREATE EXTENSION IF NOT EXISTS postgis;
CREATE SCHEMA app AUTHORIZATION delivery_migrator;
GRANT USAGE ON SCHEMA app TO delivery_app;

\connect delivery_test
CREATE EXTENSION IF NOT EXISTS postgis;
CREATE SCHEMA app AUTHORIZATION delivery_migrator;
GRANT USAGE ON SCHEMA app TO delivery_app;
