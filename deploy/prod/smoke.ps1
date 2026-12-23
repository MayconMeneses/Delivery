# Ensaio da pilha de produção nesta máquina (M6). Projeto Docker separado (delivery-prodtest),
# senhas aleatórias geradas aqui, só em memória, API em 127.0.0.1:18080. Não toca no ambiente
# de desenvolvimento. Confere: banco criado do zero com os papéis, migrations, API saudável,
# trava de produção (configuração insegura não sobe), a imagem sem root e o cadastro do primeiro
# estabelecimento com login do dono.
#
# Uso (na raiz do projeto, depois de deploy/prod/build.ps1): pwsh -File deploy/prod/smoke.ps1 -Image delivery-api:<versão>
param([Parameter(Mandatory)][string]$Image, [int]$Port = 18080)
$ErrorActionPreference = 'Stop'
$project = 'delivery-prodtest'
# Sem arquivo de segredo: as senhas de teste ficam só na memória deste processo e chegam ao Docker
# por variável de ambiente (arquivo de sobreposição em pasta temporária, apagada no fim).
$dir = Join-Path ([IO.Path]::GetTempPath()) "delivery-prodtest-$PID"
New-Item -ItemType Directory $dir | Out-Null
$override = Join-Path $dir 'smoke.override.yml'
@'
secrets:
  postgres_admin_password: !override { environment: SMOKE_ADMIN_PW }
  migrator_password: !override { environment: SMOKE_MIGRATOR_PW }
  app_password: !override { environment: SMOKE_APP_PW }
'@ | Set-Content $override

function New-Secret { -join ((1..32) | ForEach-Object { [char[]]'abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789' | Get-Random }) }
$results = [System.Collections.Generic.List[object]]::new()
function Check([string]$name, [bool]$ok, [string]$detail) { $results.Add([pscustomobject]@{ Verificação = $name; Estado = $(if ($ok) { 'PASS' } else { 'FAIL' }); Detalhe = $detail }) }
$compose = @('compose', '-p', $project, '-f', (Join-Path $PSScriptRoot 'compose.yml'), '-f', $override)

try {
  $mig = New-Secret; $app = New-Secret
  $env:SMOKE_ADMIN_PW = New-Secret; $env:SMOKE_MIGRATOR_PW = $mig; $env:SMOKE_APP_PW = $app
  $env:DELIVERY_API_IMAGE = $Image
  $env:DELIVERY_MIGRATOR_DSN = "postgres://delivery_migrator:$mig@db:5432/delivery?sslmode=disable"
  $env:DELIVERY_APP_DSN = "postgres://delivery_app:$app@db:5432/delivery?sslmode=disable"
  $env:DELIVERY_ALLOWED_ORIGINS = 'https://painel.teste.invalid'
  $env:DELIVERY_API_PORT = "$Port"

  $t0 = Get-Date
  docker @compose up -d --wait
  $up = ((Get-Date) - $t0).TotalSeconds
  Check 'pilha sobe (banco, migrations, API saudável)' ($LASTEXITCODE -eq 0) ("{0:N1} s" -f $up)

  $mstate = docker inspect -f '{{.State.ExitCode}}' "$project-migrate-1"
  Check 'migrations aplicadas' ($mstate -eq '0') "código de saída $mstate"

  $h = Invoke-WebRequest "http://127.0.0.1:$Port/healthz" -SkipHttpErrorCheck
  Check 'saúde pela porta local' ($h.StatusCode -eq 200) "$($h.StatusCode)"
  $o = Invoke-WebRequest "http://127.0.0.1:$Port/api/v1/openapi.yaml" -SkipHttpErrorCheck
  Check 'contrato da API servido' ($o.StatusCode -eq 200) "$($o.StatusCode)"
  $l = Invoke-WebRequest "http://127.0.0.1:$Port/api/v1/auth/login" -Method Post -ContentType 'application/json' `
    -Headers @{ 'X-CSRF-Protection' = '1'; Origin = 'https://painel.teste.invalid' } -Body '{"email":"ninguem@teste.invalid","password":"x"}' -SkipHttpErrorCheck
  Check 'login inexistente recusado' ($l.StatusCode -eq 401) "$($l.StatusCode)"
  $bad = Invoke-WebRequest "http://127.0.0.1:$Port/api/v1/auth/login" -Method Post -ContentType 'application/json' `
    -Headers @{ 'X-CSRF-Protection' = '1'; Origin = 'http://painel.teste.invalid' } -Body '{}' -SkipHttpErrorCheck
  Check 'origem http recusada' ($bad.StatusCode -eq 403) "$($bad.StatusCode)"

  # Primeiro estabelecimento real: cadastro pela própria imagem e login do dono pela API.
  $ownerPw = New-Secret; $env:DELIVERY_OWNER_PASSWORD = $ownerPw
  # "-e NOME" sem valor: o Docker copia do ambiente; a senha não aparece na linha de comando.
  # Mesmo comando do servidor (compose run no serviço api).
  $tout = docker @compose run --rm --no-deps -e DELIVERY_OWNER_PASSWORD --entrypoint /delivery-tenant api create -name 'Estabelecimento Ensaio' -owner-email dono@ensaio.invalid -owner-name 'Dono Ensaio' 2>&1
  Check 'cadastro de estabelecimento pela imagem' (($LASTEXITCODE -eq 0) -and ("$tout" -match 'estabelecimento criado') -and ("$tout" -notmatch [regex]::Escape($ownerPw))) "código $LASTEXITCODE"
  $ol = Invoke-WebRequest "http://127.0.0.1:$Port/api/v1/auth/login" -Method Post -ContentType 'application/json' `
    -Headers @{ 'X-CSRF-Protection' = '1'; Origin = 'https://painel.teste.invalid' } `
    -Body (@{ email = 'dono@ensaio.invalid'; password = $ownerPw } | ConvertTo-Json) -SkipHttpErrorCheck
  $cookie = "$($ol.Headers['Set-Cookie'])"
  Check 'dono entra; cookie __Host- Secure HttpOnly' (($ol.StatusCode -eq 200) -and ($cookie -match '^__Host-session=') -and ($cookie -match '(?i)secure') -and ($cookie -match '(?i)httponly')) "$($ol.StatusCode)"
  # Primeira coisa que o dono faz: trocar a senha inicial. A antiga para de valer e a nova entra.
  $newPw = New-Secret
  $base = @{ 'X-CSRF-Protection' = '1'; Origin = 'https://painel.teste.invalid' }
  $ch = Invoke-WebRequest "http://127.0.0.1:$Port/api/v1/auth/password" -Method Post -ContentType 'application/json' `
    -Headers ($base + @{ Cookie = ($cookie -split ';')[0] }) `
    -Body (@{ current_password = $ownerPw; new_password = $newPw } | ConvertTo-Json) -SkipHttpErrorCheck
  $codes = foreach ($pw in $ownerPw, $newPw) {
    (Invoke-WebRequest "http://127.0.0.1:$Port/api/v1/auth/login" -Method Post -ContentType 'application/json' -Headers $base `
      -Body (@{ email = 'dono@ensaio.invalid'; password = $pw } | ConvertTo-Json) -SkipHttpErrorCheck).StatusCode
  }
  Check 'dono troca a senha; antiga recusada, nova entra' (($ch.StatusCode -eq 204) -and (($codes -join ',') -eq '401,200')) "$($ch.StatusCode); $($codes -join ',')"
  $ownerPw = $newPw = $null; Remove-Item Env:DELIVERY_OWNER_PASSWORD

  $rls = docker exec "$project-db-1" psql -U delivery_admin -d delivery -Atc "select count(*) from pg_class c join pg_namespace n on n.oid=c.relnamespace where n.nspname='app' and c.relkind='r' and c.relname<>'goose_db_version' and not (c.relrowsecurity and c.relforcerowsecurity)"
  Check 'RLS forçado em todas as tabelas' ($rls -eq '0') "tabelas sem RLS: $rls"
  $roles = docker exec "$project-db-1" psql -U delivery_admin -d delivery -Atc "select rolname||':'||rolsuper::int||rolbypassrls::int from pg_roles where rolname in ('delivery_app','delivery_migrator') order by 1"
  Check 'papéis sem superusuário nem BYPASSRLS' (($roles -join ',') -eq 'delivery_app:00,delivery_migrator:00') ($roles -join ',')

  $user = docker inspect -f '{{.Config.User}}' $Image
  Check 'imagem sem root' ($user -eq '65534:65534') $user
  $ver = (docker logs "$project-api-1" 2>&1 | Select-String '"api ouvindo"' | Select-Object -First 1).Line
  Check 'versão no log' ($ver -match '"version":"[0-9a-f]{12}') $ver

  # Trava de produção: a mesma imagem, com cookie sem Secure, não pode subir.
  $net = "${project}_default"
  $out = docker run --rm --network $net -e "DELIVERY_APP_DSN=postgres://delivery_app:$app@db:5432/delivery" -e 'DELIVERY_ADDR=:8080' `
    -e 'DELIVERY_ALLOWED_ORIGINS=https://painel.teste.invalid' $Image 2>&1
  Check 'trava: cookie sem Secure não sobe' (($LASTEXITCODE -eq 1) -and ("$out" -match 'DELIVERY_COOKIE_SECURE=1')) "código $LASTEXITCODE"
  $out = docker run --rm --network $net -e 'DELIVERY_APP_DSN=postgres://delivery_app:dev_app_pw@db:5432/delivery' -e 'DELIVERY_ADDR=:8080' `
    -e DELIVERY_COOKIE_SECURE=1 -e DELIVERY_COOKIE_NAME=__Host-session -e 'DELIVERY_ALLOWED_ORIGINS=https://painel.teste.invalid' $Image 2>&1
  Check 'trava: senha de desenvolvimento não sobe' (($LASTEXITCODE -eq 1) -and ("$out" -match 'desenvolvimento')) "código $LASTEXITCODE"

  # Reinício da API: volta saudável sem intervenção.
  docker restart "$project-api-1" | Out-Null
  $ok = $false; $t1 = Get-Date
  while (((Get-Date) - $t1).TotalSeconds -lt 30) {
    if ((docker inspect -f '{{.State.Health.Status}}' "$project-api-1") -eq 'healthy') { $ok = $true; break }
    Start-Sleep -Milliseconds 500
  }
  Check 'API reiniciada volta saudável' $ok ("{0:N1} s" -f ((Get-Date) - $t1).TotalSeconds)
} finally {
  docker @compose down -v --remove-orphans 2>&1 | Out-Null
  Remove-Item -Recurse -Force $dir -ErrorAction SilentlyContinue
}
$results | Format-Table -AutoSize -Wrap | Out-String -Width 200
if ($results.Estado -contains 'FAIL' -or $results.Count -lt 16) { 'RESULTADO: FAIL'; exit 1 } else { 'RESULTADO: PASS' }
