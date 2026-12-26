# Base comum dos ensaios da pilha de produção (smoke.ps1 e backup-drill.ps1). Usar com ". ensaio.ps1" depois de
# definir $project. Sem arquivo de segredo: as senhas de teste ficam só na memória deste processo e chegam ao
# Docker por variável de ambiente; só a do repositório passa por um arquivo temporário, apagado no fim (contêiner
# somente leitura não aceita segredo por variável). O backup vai, criptografado, para um volume do próprio ensaio.
$dir = Join-Path ([IO.Path]::GetTempPath()) "$project-$PID"
New-Item -ItemType Directory $dir | Out-Null
$override = Join-Path $dir 'override.yml'
@'
services:
  db: { volumes: ["testrepo:/var/lib/pgbackrest"] }
  backup: { volumes: ["testrepo:/var/lib/pgbackrest"] }
secrets:
  postgres_admin_password: !override { environment: SMOKE_ADMIN_PW }
  migrator_password: !override { environment: SMOKE_MIGRATOR_PW }
  app_password: !override { environment: SMOKE_APP_PW }
  pgbackrest_repo: !override { file: "REPOFILE" }
volumes:
  testrepo:
'@.Replace('REPOFILE', (Join-Path $dir 'repo.conf').Replace('\', '/')) | Set-Content $override

function New-Secret { -join ((1..32) | ForEach-Object { [char[]]'abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789' | Get-Random }) }
$results = [System.Collections.Generic.List[object]]::new()
function Check([string]$name, [bool]$ok, [string]$detail) { $results.Add([pscustomobject]@{ Verificação = $name; Estado = $(if ($ok) { 'PASS' } else { 'FAIL' }); Detalhe = $detail }) }
$compose = @('compose', '-p', $project, '-f', (Join-Path $PSScriptRoot 'compose.yml'), '-f', $override)

function Set-EnsaioEnv([string]$Image, [string]$WebImage, [string]$DbImage, [int]$ApiPort, [int]$HttpPort, [int]$HttpsPort) {
  $env:SMOKE_ADMIN_PW = New-Secret; $env:SMOKE_MIGRATOR_PW = New-Secret; $env:SMOKE_APP_PW = New-Secret
  $env:SMOKE_REPO = "[global]`nrepo1-type=posix`nrepo1-path=/var/lib/pgbackrest`nrepo1-cipher-pass=$(New-Secret)`n"
  [IO.File]::WriteAllText((Join-Path $dir 'repo.conf'), $env:SMOKE_REPO)
  $env:DELIVERY_API_IMAGE = $Image; $env:DELIVERY_WEB_IMAGE = $WebImage; $env:DELIVERY_DB_IMAGE = $DbImage
  $env:DELIVERY_MIGRATOR_DSN = "postgres://delivery_migrator:$($env:SMOKE_MIGRATOR_PW)@db:5432/delivery?sslmode=disable"
  $env:DELIVERY_APP_DSN = "postgres://delivery_app:$($env:SMOKE_APP_PW)@db:5432/delivery?sslmode=disable"
  $env:DELIVERY_ALLOWED_ORIGINS = 'https://painel.teste.invalid'
  $env:DELIVERY_SITE = 'localhost, web'; $env:DELIVERY_CADDY_EXTRA = 'local_certs'
  $env:DELIVERY_WEB_BIND = '127.0.0.1'; $env:DELIVERY_HTTP_PORT = "$HttpPort"; $env:DELIVERY_HTTPS_PORT = "$HttpsPort"; $env:DELIVERY_API_PORT = "$ApiPort"
}

# Mostra o que aconteceu antes de tudo ser apagado.
function Show-Logs { docker @compose ps -a 2>&1 | Out-Host; docker @compose logs --tail 25 db backup cleanup web api 2>&1 | Out-Host }

# Apaga só o que é deste ensaio (contêineres, rede e volumes do projeto; o mapa é externo e fica).
function Remove-Ensaio {
  docker @compose down -v --remove-orphans 2>&1 | Out-Null
  Remove-Item -Recurse -Force $dir -ErrorAction SilentlyContinue
}
