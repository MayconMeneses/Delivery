# Ensaio da pilha de produção nesta máquina (M6). Projeto Docker separado (delivery-prodtest),
# senhas aleatórias geradas aqui, só em memória, API em 127.0.0.1:18080. Não toca no ambiente
# de desenvolvimento. Confere: banco criado do zero com os papéis, migrations, API saudável,
# trava de produção (configuração insegura não sobe), a imagem sem root e o cadastro do primeiro
# estabelecimento com login do dono.
#
# Uso (na raiz do projeto, depois de deploy/prod/build.ps1): pwsh -File deploy/prod/smoke.ps1 -Image delivery-api:<versão>
#   -WebImage delivery-web:<versão> -DbImage delivery-db:<versão> [-SolverImage delivery-solver:<versão>]
# Com -SolverImage, sobe também o perfil "rotas" (motor e OSRM; precisa do volume delivery-osrm-data, só leitura)
# e planeja uma rota de verdade em Croatá pela API, com o motor ligado e depois com ele parado.
param([Parameter(Mandatory)][string]$Image, [Parameter(Mandatory)][string]$WebImage, [Parameter(Mandatory)][string]$DbImage,
  [string]$SolverImage, [int]$Port = 18080, [int]$HttpPort = 18081, [int]$HttpsPort = 18443)
$ErrorActionPreference = 'Stop'
$project = 'delivery-prodtest'
. "$PSScriptRoot/ensaio.ps1" # senhas só em memória, Check, $compose
if ($SolverImage) { $compose += @('--profile', 'rotas') }
$expected = $SolverImage ? 36 : 29

try {
  Set-EnsaioEnv -Image $Image -WebImage $WebImage -DbImage $DbImage -ApiPort $Port -HttpPort $HttpPort -HttpsPort $HttpsPort
  if ($SolverImage) {
    $env:DELIVERY_SOLVER_IMAGE = $SolverImage; $env:DELIVERY_SOLVER_TOKEN = New-Secret
    $env:DELIVERY_SOLVER_URL = 'http://solver:8091'; $env:DELIVERY_OSRM_URL = 'http://osrm:5000'
  } else { Remove-Item Env:DELIVERY_SOLVER_IMAGE, Env:DELIVERY_SOLVER_TOKEN, Env:DELIVERY_SOLVER_URL, Env:DELIVERY_OSRM_URL -ErrorAction SilentlyContinue }

  $t0 = Get-Date
  docker @compose up -d --wait --wait-timeout 180
  $upOk = $LASTEXITCODE -eq 0; $up = ((Get-Date) - $t0).TotalSeconds
  Check 'pilha sobe (banco, migrations, API, web e backup saudáveis)' $upOk ("{0:N1} s" -f $up)
  if (-not $upOk) { Show-Logs; throw 'a pilha não subiu' }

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

  # Porta de entrada da internet: HTTPS, painel e API no mesmo endereço (certificado próprio do ensaio).
  $site = "https://localhost:$HttpsPort"
  $page = Invoke-WebRequest "$site/painel" -SkipCertificateCheck -SkipHttpErrorCheck
  Check 'painel por HTTPS, com cabeçalhos de segurança' (($page.StatusCode -eq 200) -and ($page.Content -match 'id="app"') -and
    ("$($page.Headers['Content-Security-Policy'])" -match "frame-ancestors 'none'") -and ("$($page.Headers['Strict-Transport-Security'])" -match 'max-age')) "$($page.StatusCode)"
  $cust = Invoke-WebRequest "$site/acompanhar" -SkipCertificateCheck -SkipHttpErrorCheck
  Check 'página do cliente é a própria, não o painel' (($cust.StatusCode -eq 200) -and ($cust.Content -match '<title>Acompanhe seu pedido</title>')) "$($cust.StatusCode)"
  $miss = Invoke-WebRequest "$site/api/v1/public/order-status" -Method Post -ContentType 'application/json' -Headers $base `
    -Body '{"code":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}' -SkipCertificateCheck -SkipHttpErrorCheck
  Check 'link de cliente inexistente responde 404' ($miss.StatusCode -eq 404) "$($miss.StatusCode)"
  $redir = curl.exe -s -o NUL -w '%{http_code} %{redirect_url}' "http://localhost:$HttpPort/painel"
  Check 'http vai para https' ($redir -match '^30[18] https://localhost/painel$') $redir
  $asset = [regex]::Match($page.Content, '/assets/[^"]+\.js').Value
  $as = Invoke-WebRequest "$site$asset" -SkipCertificateCheck -SkipHttpErrorCheck
  $codes = foreach ($u in '/index.html', '/sw.js', '/assets/nao-existe.js', '/healthz') { curl.exe -sk -o NUL -w '%{http_code}' "$site$u" }
  Check 'arquivos do painel e saúde pelo proxy' (($as.StatusCode -eq 200) -and ("$($as.Headers['Cache-Control'])" -match 'immutable') -and (($codes -join ',') -eq '200,200,404,200')) ($codes -join ',')
  $nf = Invoke-WebRequest "$site/nao-existe" -SkipCertificateCheck -SkipHttpErrorCheck
  $lost = Invoke-WebRequest "$site/assets/nao-existe.js" -SkipCertificateCheck -SkipHttpErrorCheck
  $codes = foreach ($u in '/', '/login', '/historico', '/financeiro', '/entregador/', '/senha', '/acompanhar/') { curl.exe -sk -o NUL -w '%{http_code}' "$site$u" }
  Check 'endereço inexistente: 404 com página própria; telas seguem 200' (($nf.StatusCode -eq 404) -and ($nf.Content -match '<title>Página não encontrada</title>') -and
    ("$($nf.Headers['Content-Security-Policy'])" -match "frame-ancestors 'none'") -and ("$($lost.Headers['Cache-Control'])" -eq 'no-cache') -and
    (($codes -join ',') -eq '200,200,200,200,200,200,200')) "$($nf.StatusCode); $($codes -join ',')"
  $ws = curl.exe -sk --http1.1 --max-time 3 -o NUL -w '%{http_code}' -H 'Connection: Upgrade' -H 'Upgrade: websocket' -H 'Sec-WebSocket-Version: 13' `
    -H 'Sec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==' -H 'Origin: https://painel.teste.invalid' -H "Cookie: $(("$($last.Headers['Set-Cookie'])" -split ';')[0])" "$site/api/v1/events"
  Check 'tempo real (WebSocket) pelo proxy' ($ws -eq '101') $ws

  # Cada pessoa conta separada no limite de login, e o cabeçalho inventado não vale nem pelo proxy nem direto na API.
  $net = "${project}_default"
  $body = '{"email":"ninguem@teste.invalid","password":"x"}'
  foreach ($c in @('172.30.250.61', 'https://localhost:8443', 'web'), @('172.30.250.62', 'http://api:8080', 'api')) {
    $target = if ($c[2] -eq 'web') { 'https://web:8443' } else { $c[1] }
    docker run --rm --network $net --ip $c[0] --entrypoint wget $WebImage -q -O /dev/null --no-check-certificate --header 'Content-Type: application/json' `
      --header 'X-CSRF-Protection: 1' --header 'X-Forwarded-For: 9.9.9.9' --post-data $body "$target/api/v1/auth/login" 2>&1 | Out-Null
  }
  $keys = @(docker exec "$project-db-1" psql -U delivery_admin -d delivery -Atc "select key from app.login_throttle where key like 'i:%'")
  Check 'endereço real de cada cliente; inventado não vale' (($keys -contains 'i:172.30.250.61') -and ($keys -contains 'i:172.30.250.62') -and
    ($keys -notcontains 'i:9.9.9.9') -and ($keys -notcontains 'i:172.30.250.10')) ($keys -join ' ')

  $bh = docker inspect -f '{{.State.Health.Status}}' "$project-backup-1"
  $info = docker exec "$project-backup-1" pgbackrest --stanza=delivery info 2>&1 | Out-String
  Check 'backup inicial feito e envio contínuo funcionando' (($bh -eq 'healthy') -and ($info -match 'full backup') -and ($info -match 'cipher: aes-256-cbc')) $bh
  $users = foreach ($i in $WebImage, "$project-backup-1") { docker inspect -f '{{.Config.User}}' $i }
  Check 'proxy e backup sem root' (($users -join ',') -eq '65534:65534,postgres') ($users -join ',')
  $pub = docker port "$project-db-1"
  Check 'banco sem porta publicada' (-not $pub) "$pub"

  $rls = docker exec "$project-db-1" psql -U delivery_admin -d delivery -Atc "select count(*) from pg_class c join pg_namespace n on n.oid=c.relnamespace where n.nspname='app' and c.relkind='r' and c.relname<>'goose_db_version' and not (c.relrowsecurity and c.relforcerowsecurity)"
  Check 'RLS forçado em todas as tabelas' ($rls -eq '0') "tabelas sem RLS: $rls"
  $roles = docker exec "$project-db-1" psql -U delivery_admin -d delivery -Atc "select rolname||':'||rolsuper::int||rolbypassrls::int from pg_roles where rolname in ('delivery_app','delivery_migrator') order by 1"
  Check 'papéis sem superusuário nem BYPASSRLS' (($roles -join ',') -eq 'delivery_app:00,delivery_migrator:00') ($roles -join ',')

  # Limpeza diária: vencidos e recentes gravados direto no banco (sem gatilhos nem chaves, só neste ensaio); ao
  # reiniciar, o serviço apaga os vencidos e deixa os recentes e o ponto aceito, que não tem prazo.
  $seed = @"
set session_replication_role = replica;
insert into app.address_observations (tenant_id, address_id, delivery_id, observed_by, location, accuracy_m, observed_at, status, reviewed_at)
select t.id, gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), public.ST_SetSRID(public.ST_MakePoint(-40.9, -4.4), 4326)::public.geography, 8,
  now() - make_interval(days => v.d), v.s, case when v.s = 'pending' then null else now() end
from app.tenants t, (values ('pending', 181), ('rejected', 181), ('accepted', 181), ('pending', 179)) v(s, d);
insert into app.courier_positions (tenant_id, courier_id, location, accuracy_m, received_at)
select t.id, gen_random_uuid(), public.ST_SetSRID(public.ST_MakePoint(-40.9, -4.4), 4326)::public.geography, 8, now() - make_interval(days => v.d)
from app.tenants t, (values (31), (29)) v(d);
insert into app.sessions (id, tenant_id, user_id, token_hash, created_at, expires_at)
select gen_random_uuid(), t.id, gen_random_uuid(), repeat('a', 64), now() - interval '7 months 1 day', now() - interval '7 months' from app.tenants t;
insert into app.idempotency_keys (tenant_id, actor_user_id, key, operation, request_hash, expires_at)
select t.id, gen_random_uuid(), 'ensaio-' || v.k, 'ensaio', 'x', now() + v.i from app.tenants t, (values ('vencida', interval '-1 hour'), ('valida', interval '1 hour')) v(k, i);
"@
  $left = "select (select string_agg(status || ' ' || (now()::date - observed_at::date), ', ' order by status, observed_at) from app.address_observations) || ' | ' || (select string_agg((now()::date - received_at::date)::text, ', ' order by received_at) from app.courier_positions) || ' | logins vencidos ' || (select count(*) from app.sessions where expires_at < now()) || ', em uso ' || (select least(count(*), 1) from app.sessions where expires_at > now()) || ' | ' || (select string_agg(key, ', ' order by key) from app.idempotency_keys where operation = 'ensaio')"
  $seed | docker exec -i "$project-db-1" psql -U delivery_admin -d delivery -v ON_ERROR_STOP=1 -q | Out-Null
  $before = docker exec "$project-db-1" psql -U delivery_admin -d delivery -Atc $left
  docker restart "$project-cleanup-1" | Out-Null
  $ch = ''; $t2 = Get-Date
  while ($ch -ne 'healthy' -and ((Get-Date) - $t2).TotalSeconds -lt 30) { Start-Sleep -Milliseconds 500; $ch = docker inspect -f '{{.State.Health.Status}}' "$project-cleanup-1" }
  $after = docker exec "$project-db-1" psql -U delivery_admin -d delivery -Atc $left
  Check 'limpeza diária apaga só o que venceu' (($before -eq 'accepted 181, pending 181, pending 179, rejected 181 | 31, 29 | logins vencidos 1, em uso 1 | ensaio-valida, ensaio-vencida') -and
    ($after -eq 'accepted 181, pending 179 | 29 | logins vencidos 0, em uso 1 | ensaio-valida')) "antes: $before; depois: $after"
  $cport = docker port "$project-cleanup-1"
  Check 'limpeza diária saudável e sem porta publicada' (($ch -eq 'healthy') -and -not $cport) "$ch $cport"

  $user = docker inspect -f '{{.Config.User}}' $Image
  Check 'imagem sem root' ($user -eq '65534:65534') $user
  $ver = (docker logs "$project-api-1" 2>&1 | Select-String '"api ouvindo"' | Select-Object -First 1).Line
  Check 'versão no log' ($ver -match '"version":"[0-9a-f]{12}') $ver

  # Trava de produção: a mesma imagem, com cookie sem Secure, não pode subir.
  $out = docker run --rm --network $net -e "DELIVERY_APP_DSN=postgres://delivery_app:$($env:SMOKE_APP_PW)@db:5432/delivery" -e 'DELIVERY_ADDR=:8080' `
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
  if ($results.Estado -contains 'FAIL') { Show-Logs }
  Remove-Ensaio
}
$results | Format-Table -AutoSize -Wrap | Out-String -Width 200
if ($results.Estado -contains 'FAIL' -or $results.Count -lt $expected) { 'RESULTADO: FAIL'; exit 1 } else { 'RESULTADO: PASS' }
