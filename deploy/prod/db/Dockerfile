# Banco com PostGIS e pgBackRest: a mesma imagem serve o Postgres e o contêiner de backup.
# Base oficial do PostgreSQL 17.12 em Debian 13 (os pacotes do Debian 11 pararam de ser publicados).
FROM postgres:17.12-trixie@sha256:00bac32e99d4924150fa2a55aa5ae7ef0cea493b04f9484af55219ca20152a57
# pgBackRest mínimo 2.59.3: as versões anteriores tinham falha na criptografia do repositório.
ARG PGBACKREST=2.60.2
ARG POSTGIS=3.7.0
RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates "pgbackrest=${PGBACKREST}-*" \
      "postgresql-17-postgis-3=${POSTGIS}+dfsg-*" "postgresql-17-postgis-3-scripts=${POSTGIS}+dfsg-*" \
 && rm -rf /var/lib/apt/lists/* \
 && mkdir -p /etc/pgbackrest/conf.d /var/lib/pgbackrest /var/log/pgbackrest /var/spool/pgbackrest \
 && chown -R postgres:postgres /etc/pgbackrest /var/lib/pgbackrest /var/log/pgbackrest /var/spool/pgbackrest \
 && postgres --version | grep -F ' 17.12 '
COPY pgbackrest.conf /etc/pgbackrest/pgbackrest.conf
COPY --chmod=0755 backup-loop.sh backup-health.sh /usr/local/bin/
