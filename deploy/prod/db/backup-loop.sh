#!/bin/sh
# Contêiner "backup": prepara o repositório, faz uma cópia completa por semana e uma incremental por dia.
# O envio contínuo (WAL, que dá o RPO de minutos) é do próprio Postgres, pelo archive_command.
set -u
pg="pgbackrest --stanza=delivery"
state=/tmp/backup; mkdir -p "$state"

until $pg stanza-create && $pg check; do
  echo "repositório de backup indisponível; nova tentativa em 30 s" >&2
  sleep 30
done

while :; do
  now=$(date +%s)
  last=$(cat "$state/ok" 2>/dev/null || echo 0)
  full=$($pg info --output=json | tr ',{' '\n\n' | sed -n 's/^"label":"\([0-9-]*F\)"$/\1/p' | tail -1)
  type=incr
  if [ -z "$full" ]; then
    type=full
  else
    d=$(echo "$full" | sed 's/^\(....\)\(..\)\(..\)-\(..\)\(..\).*/\1-\2-\3 \4:\5/')
    [ $((now - $(date -d "$d" +%s))) -ge 601200 ] && type=full # 6 dias e 23 horas
  fi
  if [ $((now - last)) -ge 86400 ]; then
    if $pg --type=$type backup; then date +%s > "$state/ok"; else echo "backup falhou; nova tentativa em 10 min" >&2; sleep 540; fi
  fi
  sleep 60
done
