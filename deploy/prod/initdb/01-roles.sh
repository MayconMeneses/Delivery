#!/bin/sh
# Executado uma única vez pelo Postgres, na criação do volume (mesmos papéis do ambiente de
# desenvolvimento, deploy/initdb). As senhas vêm de arquivos de segredo montados no contêiner,
# nunca deste repositório:
#   DELIVERY_MIGRATOR_PASSWORD_FILE  senha do delivery_migrator (dono do esquema, roda migrations)
#   DELIVERY_APP_PASSWORD_FILE       senha do delivery_app (aplicação: sem BYPASSRLS, não é dona de nada)
set -eu
migrator_pw=$(cat "$DELIVERY_MIGRATOR_PASSWORD_FILE")
app_pw=$(cat "$DELIVERY_APP_PASSWORD_FILE")
[ ${#migrator_pw} -ge 20 ] || { echo "senha do migrador curta demais (mínimo 20)"; exit 1; }
[ ${#app_pw} -ge 20 ] || { echo "senha da aplicação curta demais (mínimo 20)"; exit 1; }

psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname postgres \
  -v migrator_pw="$migrator_pw" -v app_pw="$app_pw" <<'SQL'
CREATE ROLE delivery_migrator LOGIN PASSWORD :'migrator_pw' NOSUPERUSER NOCREATEROLE NOBYPASSRLS;
CREATE ROLE delivery_app      LOGIN PASSWORD :'app_pw'      NOSUPERUSER NOCREATEROLE NOCREATEDB NOBYPASSRLS;
ALTER ROLE delivery_migrator SET search_path = app, public;
ALTER ROLE delivery_app      SET search_path = app, public;
CREATE DATABASE delivery OWNER delivery_migrator;
\connect delivery
CREATE EXTENSION IF NOT EXISTS postgis;
CREATE SCHEMA app AUTHORIZATION delivery_migrator;
GRANT USAGE ON SCHEMA app TO delivery_app;
SQL
