# Ensaio de backup e restauração da pilha de produção (M6): RPO 15 min, RTO 4 h.
# Cria o banco, grava dados fictícios, mata o Postgres sem aviso, perde o volume de dados e restaura do repositório
# criptografado: (1) até o último instante enviado e (2) até um horário escolhido, antes de um "apagão" de dados.
# Aqui o repositório é um volume local; o envio ao servidor externo só é provado no servidor.
#
# Uso (na raiz do projeto): pwsh -File deploy/prod/backup-drill.ps1 -Image ... -WebImage ... -DbImage ...
param([Parameter(Mandatory)][string]$Image, [Parameter(Mandatory)][string]$WebImage, [Parameter(Mandatory)][string]$DbImage)
$ErrorActionPreference = 'Stop'
$project = 'delivery-backupdrill'
. "$PSScriptRoot/ensaio.ps1"
$db = "$project-db-1"
function Sql([string]$q, [string]$c = $db) { (docker exec $c psql -U delivery_admin -d delivery -v ON_ERROR_STOP=1 -Atc $q) -join "`n" }
$repoVol = "${project}_testrepo"

# Restaura num volume novo, sobe um Postgres isolado (sem rede e sem enviar WAL) e devolve o nome do contêiner.
function Restore([string]$name, [string[]]$extra, [string]$repo = $env:SMOKE_REPO) {
  $env:DRILL_REPO = $repo
  docker volume create --label "com.docker.compose.project=$project" "$project-$name" | Out-Null
  $sh = 'umask 077; printf "%s" "$DRILL_REPO" > /etc/pgbackrest/conf.d/repo.conf; exec pgbackrest --stanza=delivery --archive-mode=off restore "$@"'
  docker run --rm --user postgres -e DRILL_REPO -v "$project-${name}:/var/lib/postgresql/data" -v "${repoVol}:/var/lib/pgbackrest" --entrypoint sh $DbImage -c $sh restore @extra 2>&1 | Out-Host
  if ($LASTEXITCODE -ne 0) { return $null }
  # O restore_command do Postgres também lê o repositório: precisa da mesma configuração.
  $run = 'umask 077; printf "%s" "$DRILL_REPO" > /etc/pgbackrest/conf.d/repo.conf; exec postgres'
  docker run -d --name "$project-$name" --network none --user postgres --init -e DRILL_REPO -v "$project-${name}:/var/lib/postgresql/data" -v "${repoVol}:/var/lib/pgbackrest" --entrypoint sh $DbImage -c $run | Out-Null
  foreach ($i in 1..120) {
    if ((docker exec "$project-$name" psql -U delivery_admin -d postgres -Atc 'select pg_is_in_recovery()' 2>$null) -eq 'f') { return "$project-$name" }
    Start-Sleep 1
  }
  docker logs --tail 30 "$project-$name" 2>&1 | Out-Host
  return $null
}

try {
  Set-EnsaioEnv -Image $Image -WebImage $WebImage -DbImage $DbImage -ApiPort 18090 -HttpPort 18091 -HttpsPort 18493
  $env:DELIVERY_ARCHIVE_TIMEOUT = '20' # em produção 300; menor aqui só para o ensaio não esperar 5 min
  docker @compose up -d --wait --wait-timeout 180 db backup
  if ($LASTEXITCODE -ne 0) { Show-Logs; throw 'a pilha não subiu' }
  Check 'banco no ar e primeira cópia feita' ($LASTEXITCODE -eq 0) ''
  docker @compose run --rm migrate 2>&1 | Out-Null
  $env:DELIVERY_OWNER_PASSWORD = New-Secret
  docker @compose run --rm --no-deps -e DELIVERY_OWNER_PASSWORD --entrypoint /delivery-tenant api create -name 'Antes do Apagao' -owner-email antes@ensaio.invalid -owner-name 'Dono' 2>&1 | Out-Null
  Check 'dados gravados depois da cópia' ((Sql "select count(*) from app.tenants where name='Antes do Apagao'") -eq '1') ''
  Start-Sleep 2
  $alvo = Sql "select to_char(clock_timestamp(),'YYYY-MM-DD HH24:MI:SS.USOF')"
  Start-Sleep 2
  Sql "update app.tenants set name='ESTRAGADO'" | Out-Null

  # Perda medida: relógio gravado a cada segundo até o Postgres ser morto sem aviso.
  Sql 'create table public.batida (t timestamptz)' | Out-Null
  foreach ($i in 1..45) { Sql 'insert into public.batida values (clock_timestamp())' | Out-Null; Start-Sleep -Milliseconds 800 }
  $ultima = [double](Sql 'select extract(epoch from max(t)) from public.batida')
  $tabelas = Sql "select count(*) from pg_tables where schemaname='app'"
  docker kill $db | Out-Null
  docker @compose rm -sf db backup migrate 2>&1 | Out-Null
  docker volume rm "${project}_pgdata" | Out-Null
  Check 'volume do banco perdido' (-not (docker volume ls -q --filter "name=^${project}_pgdata$")) ''

  $claro = docker run --rm --user postgres -v "${repoVol}:/r:ro" --entrypoint sh $DbImage -c "grep -rlaE 'ensaio.invalid|PostgreSQL|delivery_app' /r | wc -l; find /r -type f | wc -l"
  Check 'repositório criptografado (nada legível)' (($claro[0].Trim() -eq '0') -and ([int]$claro[1] -gt 5)) "legíveis: $($claro[0]) de $($claro[1]) arquivos"
  $errada = Restore 'chave-errada' @() ($env:SMOKE_REPO -replace 'cipher-pass=.*', "cipher-pass=$(New-Secret)")
  Check 'sem a chave certa não restaura' (-not $errada) ''

  $t0 = Get-Date
  $r1 = Restore 'ultimo' @()
  $rto = ((Get-Date) - $t0).TotalSeconds
  Check 'restaura até o último envio' ([bool]$r1) ("RTO {0:N0} s nesta máquina" -f $rto)
  $perda = $ultima - [double](Sql 'select extract(epoch from max(t)) from public.batida' $r1)
  Check 'perda dentro do intervalo de envio' (($perda -ge 0) -and ($perda -le 40)) ("{0:N1} s (intervalo do ensaio: 20 s)" -f $perda)
  $rls = Sql "select count(*) from pg_class c join pg_namespace n on n.oid=c.relnamespace where n.nspname='app' and c.relkind='r' and c.relname<>'goose_db_version' and not (c.relrowsecurity and c.relforcerowsecurity)" $r1
  Check 'tabelas e RLS iguais' (((Sql "select count(*) from pg_tables where schemaname='app'" $r1) -eq $tabelas) -and ($rls -eq '0')) "$tabelas tabelas"

  $r2 = Restore 'horario' @('--type=time', "--target=$alvo", '--target-action=promote')
  Check 'volta ao horário antes do estrago' ($r2 -and ((Sql "select string_agg(name, ',') from app.tenants" $r2) -eq 'Antes do Apagao')) $alvo
} finally {
  if ($results.Estado -contains 'FAIL') { Show-Logs }
  foreach ($n in 'chave-errada', 'ultimo', 'horario') { docker rm -f "$project-$n" 2>&1 | Out-Null; docker volume rm "$project-$n" 2>&1 | Out-Null }
  Remove-Ensaio
}
$results | Format-Table -AutoSize -Wrap | Out-String -Width 200
if ($results.Estado -contains 'FAIL' -or $results.Count -lt 9) { 'RESULTADO: FAIL'; exit 1 } else { 'RESULTADO: PASS' }
