#!/bin/sh
# Saudável = última cópia há menos de 26 h E o envio contínuo funcionando (a última tentativa deu certo).
set -eu
[ $(($(date +%s) - $(cat /tmp/backup/ok))) -lt 93600 ]
ok=$(psql -U delivery_admin -d postgres -Atc "SELECT last_archived_time IS NOT NULL AND (last_failed_time IS NULL OR last_failed_time < last_archived_time) FROM pg_stat_archiver")
[ "$ok" = t ]
