# Ensaio de restauração (M5, cenário crítico 12 do §24).
# Copia o banco "delivery" com pg_dump, restaura numa base nova, confere linha por linha e mede
# o tempo de cada etapa. Não altera o banco de origem. No fim apaga a cópia e o arquivo.
#
# Uso (na raiz do projeto, com o contêiner delivery-db no ar):
#   powershell -File deploy/restore-drill.ps1 [-Source delivery] [-Target delivery_restore] [-Keep]
#
# Limites deste ensaio (ver docs/m5-homologacao.md): mesmo contêiner e mesmo disco da origem
# (não é independente da falha), cópia sem criptografia e só local. Servem para medir o tempo e
# provar que a cópia volta inteira; o backup de produção depende da hospedagem (D-10).
param(
  [string]$Source = 'delivery',
  [string]$Target = 'delivery_restore',
  [switch]$Keep
)
$ErrorActionPreference = 'Stop'
if ($Target -eq $Source -or $Target -notmatch '^delivery_restore') { throw "destino precisa começar com delivery_restore e ser diferente da origem" }

function Invoke-Db([string]$db, [string]$sql) {
  $out = docker exec delivery-db psql -U delivery_admin -d $db -v ON_ERROR_STOP=1 -Atc $sql
  if ($LASTEXITCODE -ne 0) { throw "psql falhou em ${db}: $sql" }
  return $out
}
function Get-Counts([string]$db) {
  # Contagem exata por tabela do esquema app. Como delivery_admin: enxerga todas as linhas.
  $tables = Invoke-Db $db "select table_name from information_schema.tables where table_schema = 'app' and table_type = 'BASE TABLE' order by 1"
  $counts = [ordered]@{}
  foreach ($t in $tables) { $counts[$t] = [int64](Invoke-Db $db "select count(*) from app.`"$t`"") }
  return $counts
}

$dump = "/tmp/$Target.dump"
$watch = [Diagnostics.Stopwatch]::StartNew()

# 1) Cópia
$before = Get-Counts $Source
$version = Invoke-Db $Source "select max(version_id) from app.goose_db_version where is_applied"
$t0 = $watch.Elapsed
docker exec delivery-db pg_dump -U delivery_admin -d $Source -Fc -f $dump
if ($LASTEXITCODE -ne 0) { throw 'pg_dump falhou' }
$dumpTime = $watch.Elapsed - $t0
$size = docker exec delivery-db stat -c %s $dump

# 2) Restauração numa base nova
$t1 = $watch.Elapsed
Invoke-Db 'postgres' "drop database if exists $Target" | Out-Null
Invoke-Db 'postgres' "create database $Target owner delivery_migrator" | Out-Null
docker exec delivery-db pg_restore -U delivery_admin -d $Target --exit-on-error $dump
if ($LASTEXITCODE -ne 0) { throw 'pg_restore falhou' }
$restoreTime = $watch.Elapsed - $t1

# 3) Conferência
$t2 = $watch.Elapsed
$after = Get-Counts $Target
$diff = @()
foreach ($t in $before.Keys) { if ($before[$t] -ne $after[$t]) { $diff += "$t origem=$($before[$t]) cópia=$($after[$t])" } }
foreach ($t in $after.Keys) { if (-not $before.Contains($t)) { $diff += "$t só na cópia" } }
$restoredVersion = Invoke-Db $Target "select max(version_id) from app.goose_db_version where is_applied"
$noRls = Invoke-Db $Target "select c.relname from pg_class c join pg_namespace n on n.oid = c.relnamespace where n.nspname = 'app' and c.relkind = 'r' and c.relname <> 'goose_db_version' and not (c.relrowsecurity and c.relforcerowsecurity)"
# Políticas e permissões do papel da aplicação: iguais às da origem.
$secSql = "select (select count(*) from pg_policies where schemaname = 'app') || '/' || (select count(*) from information_schema.role_table_grants where grantee = 'delivery_app' and table_schema = 'app')"
$secBefore = Invoke-Db $Source $secSql
$secAfter = Invoke-Db $Target $secSql
$owner = Invoke-Db $Target "select pg_get_userbyid(datdba) from pg_database where datname = current_database()"
$checkTime = $watch.Elapsed - $t2

$rows = ($after.Values | Measure-Object -Sum).Sum
"tabelas: $($after.Count); linhas: $rows; versão do esquema: origem $version, cópia $restoredVersion"
"cópia: {0:N1} s ({1:N1} MB); restauração: {2:N1} s; conferência: {3:N1} s; total: {4:N1} s" -f $dumpTime.TotalSeconds, ($size / 1MB), $restoreTime.TotalSeconds, $checkTime.TotalSeconds, $watch.Elapsed.TotalSeconds
"dono da cópia: $owner; políticas/permissões do app: origem $secBefore, cópia $secAfter"
$ok = $true
if ($diff.Count) { $ok = $false; "DIFERENÇAS:"; $diff }
if ($restoredVersion -ne $version) { $ok = $false; "versão do esquema diferente" }
if ($secBefore -ne $secAfter) { $ok = $false; "políticas ou permissões diferentes" }
if ($noRls) { $ok = $false; "tabelas sem RLS forçado na cópia: $noRls" }

if (-not $Keep) {
  Invoke-Db 'postgres' "drop database if exists $Target" | Out-Null
  docker exec delivery-db rm -f $dump
  'cópia e arquivo apagados'
} else {
  "cópia mantida em $Target (apague com: drop database $Target); arquivo $dump no contêiner"
}
if ($ok) { 'RESULTADO: PASS' } else { 'RESULTADO: FAIL'; exit 1 }
