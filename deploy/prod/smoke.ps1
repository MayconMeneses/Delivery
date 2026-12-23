# Ensaio da pilha de produção nesta máquina (M6). Projeto Docker separado (delivery-prodtest),
# senhas aleatórias geradas aqui, só em memória, API em 127.0.0.1:18080. Não toca no ambiente
# de desenvolvimento. Confere: banco criado do zero com os papéis, migrations, API saudável,
# trava de produção (configuração insegura não sobe), a imagem sem root e o cadastro do primeiro
# estabelecimento com login do dono.
#
# Uso (na raiz do projeto, depois de deploy/prod/build.ps1): pwsh -File deploy/prod/smoke.ps1 -Image delivery-api:<versão> [-SolverImage delivery-solver:<versão>]
# Com -SolverImage, sobe também o perfil "rotas" (motor e OSRM; precisa do volume delivery-osrm-data, só leitura)
# e planeja uma rota de verdade em Croatá pela API, com o motor ligado e depois com ele parado.
param([Parameter(Mandatory)][string]$Image, [string]$SolverImage, [int]$Port = 18080)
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
if ($SolverImage) { $compose += @('--profile', 'rotas') }
$expected = $SolverImage ? 23 : 16

try {
  $mig = New-Secret; $app = New-Secret
  $env:SMOKE_ADMIN_PW = New-Secret; $env:SMOKE_MIGRATOR_PW = $mig; $env:SMOKE_APP_PW = $app
  $env:DELIVERY_API_IMAGE = $Image
  $env:DELIVERY_MIGRATOR_DSN = "postgres://delivery_migrator:$mig@db:5432/delivery?sslmode=disable"
  $env:DELIVERY_APP_DSN = "postgres://delivery_app:$app@db:5432/delivery?sslmode=disable"
  $env:DELIVERY_ALLOWED_ORIGINS = 'https://painel.teste.invalid'
  $env:DELIVERY_API_PORT = "$Port"
  if ($SolverImage) {
    $env:DELIVERY_SOLVER_IMAGE = $SolverImage; $env:DELIVERY_SOLVER_TOKEN = New-Secret
    $env:DELIVERY_SOLVER_URL = 'http://solver:8091'; $env:DELIVERY_OSRM_URL = 'http://osrm:5000'
  } else { Remove-Item Env:DELIVERY_SOLVER_IMAGE, Env:DELIVERY_SOLVER_TOKEN, Env:DELIVERY_SOLVER_URL, Env:DELIVERY_OSRM_URL -ErrorAction SilentlyContinue }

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
    $last = Invoke-WebRequest "http://127.0.0.1:$Port/api/v1/auth/login" -Method Post -ContentType 'application/json' -Headers $base `
      -Body (@{ email = 'dono@ensaio.invalid'; password = $pw } | ConvertTo-Json) -SkipHttpErrorCheck
    $last.StatusCode
  }
  Check 'dono troca a senha; antiga recusada, nova entra' (($ch.StatusCode -eq 204) -and (($codes -join ',') -eq '401,200')) "$($ch.StatusCode); $($codes -join ',')"
  $ownerPw = $newPw = $null; Remove-Item Env:DELIVERY_OWNER_PASSWORD

  if ($SolverImage) {
    $session = ("$($last.Headers['Set-Cookie'])" -split ';')[0]
    function Api([string]$method, [string]$path, $body) {
      $r = Invoke-WebRequest "http://127.0.0.1:$Port/api/v1$path" -Method $method -ContentType 'application/json' -SkipHttpErrorCheck `
        -Headers ($base + @{ Cookie = $session; 'Idempotency-Key' = [guid]::NewGuid().ToString() }) -Body ($body | ConvertTo-Json -Depth 5)
      if ($r.StatusCode -ge 300) { throw "$method $path -> $($r.StatusCode): $($r.Content)" }
      $r.Content | ConvertFrom-Json
    }
    $rev = docker inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' $SolverImage
    Check 'motor: rótulo com o mesmo commit da etiqueta' ($rev -and ($SolverImage -eq "delivery-solver:$rev")) $rev
    Check 'motor e API do mesmo commit' (($SolverImage -split ':')[1] -eq ($Image -split ':')[1]) "$SolverImage / $Image"
    $su = docker inspect -f '{{.Config.User}}' $SolverImage
    Check 'motor sem root' ($su -eq '65534:65534') $su
    $ports = "$(docker port "$project-solver-1")$(docker port "$project-osrm-1")"
    Check 'motor e OSRM sem porta publicada' ($ports -eq '') $ports

    # Dados fictícios em ruas de Croatá: dois pedidos prontos e um entregador disponível.
    Api PUT '/establishment/location' @{ lat = -4.4047; lng = -40.9108; expected_version = 0 } | Out-Null
    $n = 0
    foreach ($pt in @(-4.4010, -40.9080), @(-4.4080, -40.9060)) {
      $n++
      $cust = Api POST '/customers' @{ name = "Cliente Ensaio $n" }
      $addr = Api POST "/customers/$($cust.id)/addresses" @{ street = "Rua Ensaio $n"; city = 'Croatá'; state = 'CE'; lat = $pt[0]; lng = $pt[1]; location_confirmed = $true }
      $ord = Api POST '/orders' @{ customer_id = $cust.id; address_id = $addr.id; payment_method = 'pix'; items = @(@{ description = 'Item'; quantity = 1; unit_price_cents = 1000 }) }
      Api POST "/orders/$($ord.id)/advance" @{ to = 'ready'; expected_version = $ord.version } | Out-Null
    }
    $cour = Api POST '/couriers' @{ name = 'Entregador Ensaio' }
    Api POST "/couriers/$($cour.id)/status" @{ status = 'available' } | Out-Null

    $plan = Api POST '/route-plans' @{}
    $stops = @($plan.routes | ForEach-Object { $_.stops }).Count
    Check 'rota calculada pelo motor (OR-Tools)' (($plan.status -eq 'proposed') -and ($plan.engine -eq 'or-tools-routing') -and ($stops -eq 2)) "$($plan.engine) $($plan.engine_version), $stops paradas"
    Check 'distâncias pelas ruas (OSRM)' ($plan.estimate_method -eq 'road_network') $plan.estimate_method
    docker stop -t 5 "$project-solver-1" | Out-Null
    $plan = Api POST '/route-plans' @{}
    Check 'motor parado: a rota sai pela reserva' (($plan.status -eq 'proposed') -and ($plan.engine -eq 'go-insertion-relocate')) $plan.engine
  }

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
if ($results.Estado -contains 'FAIL' -or $results.Count -lt $expected) { 'RESULTADO: FAIL'; exit 1 } else { 'RESULTADO: PASS' }
