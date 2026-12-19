# Ensaio de resiliência (M5). Sobe uma API própria ligada a uma CÓPIA do banco e mede o que
# acontece quando o banco trava, quando cai e volta, e quando a API reinicia:
#   - a API não pode cair nem ficar presa; a checagem de saúde avisa em poucos segundos;
#   - nenhum comando pode parecer aceito sem ter sido gravado;
#   - quando o banco volta, a mesma sessão continua valendo, sem reiniciar a API;
#   - o mesmo comando reenviado (mesma Idempotency-Key) é gravado uma vez só.
#
# ATENÇÃO: pausa e para o contêiner delivery-db inteiro (o banco de desenvolvimento também fica
# fora do ar por alguns segundos). Os dados alterados são só os da cópia.
#
# Uso (PowerShell 7, na raiz do projeto, com a cópia criada antes):
#   powershell -File deploy/restore-drill.ps1 -Keep        # cria delivery_restore
#   pwsh -File deploy/resilience-drill.ps1 [-Binary caminho\delivery-api.exe] [-Port 8092]
#   docker exec delivery-db psql -U delivery_admin -d postgres -c "drop database delivery_restore"
param(
  [string]$Binary = "$env:TEMP\delivery-api.exe",
  [int]$Port = 8092,
  [string]$Db = 'delivery_restore',
  [string]$SeedEnv = 'deploy/dev-seed.local.env',
  [int]$RequestTimeoutSec = 15 # prazo por requisição da API (httpapi.Config.RequestTimeout)
)
$ErrorActionPreference = 'Stop'
if ($PSVersionTable.PSVersion.Major -lt 7) { throw 'use PowerShell 7 (pwsh)' }
if ($Db -notmatch '^delivery_restore') { throw 'o ensaio só roda numa cópia (base delivery_restore*)' }
$api = "http://127.0.0.1:$Port"
$results = [System.Collections.Generic.List[object]]::new()
function Check([string]$name, [bool]$ok, [string]$detail) {
  $results.Add([pscustomobject]@{ Verificacao = $name; Resultado = $(if ($ok) { 'PASS' } else { 'FAIL' }); Detalhe = $detail })
}
function Req([string]$method, [string]$path, $body = $null, [string]$key = '', [int]$timeout = 60) {
  $h = @{ 'X-CSRF-Protection' = '1' }
  if ($key) { $h['Idempotency-Key'] = $key }
  $sw = [Diagnostics.Stopwatch]::StartNew()
  try {
    $p = @{ Method = $method; Uri = "$api$path"; WebSession = $script:sess; Headers = $h; SkipHttpErrorCheck = $true; TimeoutSec = $timeout }
    if ($null -ne $body) { $p.Body = ($body | ConvertTo-Json); $p.ContentType = 'application/json' }
    $r = Invoke-WebRequest @p
    return [pscustomobject]@{ Status = [int]$r.StatusCode; Ms = $sw.ElapsedMilliseconds; Replayed = ("$($r.Headers['Idempotent-Replayed'])" -eq 'true') }
  } catch {
    return [pscustomobject]@{ Status = 0; Ms = $sw.ElapsedMilliseconds; Replayed = $false }
  }
}
function Wait-Health([int]$maxSec) {
  $sw = [Diagnostics.Stopwatch]::StartNew()
  while ($sw.Elapsed.TotalSeconds -lt $maxSec) {
    if ((Req GET '/healthz' -timeout 3).Status -eq 200) { return $sw.Elapsed.TotalSeconds }
    Start-Sleep -Milliseconds 250
  }
  return -1
}
function Start-Api {
  $env:DELIVERY_APP_DSN = "postgres://delivery_app:dev_app_pw@[::1]:5433/$Db" + '?sslmode=disable'
  $env:DELIVERY_ADDR = "127.0.0.1:$Port"; $env:DELIVERY_ALLOWED_ORIGINS = 'http://localhost:5173'
  foreach ($v in 'DELIVERY_SOLVER_URL', 'DELIVERY_SOLVER_TOKEN', 'DELIVERY_OSRM_URL', 'DELIVERY_TRACKING_ENABLED') { Remove-Item "Env:$v" -ErrorAction SilentlyContinue }
  $p = Start-Process -FilePath $Binary -RedirectStandardOutput "$env:TEMP\api-resil.out" -RedirectStandardError "$env:TEMP\api-resil.err" -WindowStyle Hidden -PassThru
  if ((Wait-Health 20) -lt 0) { throw 'API não subiu' }
  return $p
}
function Count-Customers([string]$name) {
  [int](docker exec delivery-db psql -U delivery_admin -d $Db -Atc "select count(*) from app.customers where name = '$name'")
}
function Wait-DbReady {
  for ($i = 0; $i -lt 120; $i++) {
    docker exec delivery-db pg_isready -U delivery_admin -q 2>$null
    if ($LASTEXITCODE -eq 0) { return }
    Start-Sleep -Milliseconds 500
  }
  throw 'banco não voltou'
}

$proc = Start-Api
try {
  # Sessão do dono do estabelecimento de demonstração (senha só em memória, nunca impressa).
  $pw = (Get-Content $SeedEnv | Where-Object { $_ -match '^DELIVERY_SEED_PASSWORD=' }) -replace '^DELIVERY_SEED_PASSWORD=', ''
  $login = Invoke-WebRequest -Method Post -Uri "$api/api/v1/auth/login" -ContentType 'application/json' -Headers @{ 'X-CSRF-Protection' = '1' } `
    -Body (@{ email = 'dono@demo.invalid'; password = $pw } | ConvertTo-Json) -SessionVariable sess -SkipHttpErrorCheck
  $pw = $null
  $script:sess = $sess
  if ($login.StatusCode -ne 200) { throw "login falhou: $($login.StatusCode)" }
  Check 'linha de base: sessão válida' ((Req GET '/api/v1/me').Status -eq 200) ''

  # 1) Banco travado (contêiner pausado: conexões abertas, sem resposta).
  docker pause delivery-db | Out-Null
  $h = Req GET '/healthz' -timeout 10
  Check 'banco travado: saúde avisa rápido' ($h.Status -eq 503 -and $h.Ms -lt 4000) "status $($h.Status) em $($h.Ms) ms"
  $q = Req GET '/api/v1/orders' -timeout 60
  Check 'banco travado: leitura responde 503 no prazo' ($q.Status -eq 503 -and $q.Ms -le ($RequestTimeoutSec + 2) * 1000) "status $($q.Status) em $($q.Ms) ms"
  $nameA = "Ensaio resiliencia A $(Get-Date -Format HHmmss)"; $keyA = [guid]::NewGuid().ToString()
  $c = Req POST '/api/v1/customers' @{ name = $nameA; phone = '88999990000' } $keyA -timeout 60
  Check 'banco travado: comando recusado (503) no prazo' ($c.Status -eq 503 -and $c.Ms -le ($RequestTimeoutSec + 2) * 1000) "status $($c.Status) em $($c.Ms) ms"
  docker unpause delivery-db | Out-Null
  $rec = Wait-Health 60
  Check 'banco destravado: API volta sozinha' ($rec -ge 0) ("{0:N1} s" -f $rec)
  Check 'banco destravado: mesma sessão vale' ((Req GET '/api/v1/me').Status -eq 200) ''
  Check 'banco destravado: comando recusado não foi gravado' ((Count-Customers $nameA) -eq 0) ''

  # 2) Banco fora do ar (contêiner parado: conexões recusadas).
  docker stop -t 5 delivery-db | Out-Null
  $h = Req GET '/healthz' -timeout 10
  Check 'banco parado: saúde avisa rápido' ($h.Status -eq 503 -and $h.Ms -lt 4000) "status $($h.Status) em $($h.Ms) ms"
  $q = Req GET '/api/v1/orders' -timeout 60
  Check 'banco parado: leitura responde 503 rápido' ($q.Status -eq 503 -and $q.Ms -lt 5000) "status $($q.Status) em $($q.Ms) ms"
  $nameB = "Ensaio resiliencia B $(Get-Date -Format HHmmss)"; $keyB = [guid]::NewGuid().ToString()
  $c = Req POST '/api/v1/customers' @{ name = $nameB; phone = '88999990000' } $keyB -timeout 60
  Check 'banco parado: comando recusado (503) rápido' ($c.Status -eq 503 -and $c.Ms -lt 5000) "status $($c.Status) em $($c.Ms) ms"
  $sw = [Diagnostics.Stopwatch]::StartNew()
  docker start delivery-db | Out-Null
  Wait-DbReady
  $rec = Wait-Health 60
  Check 'banco de volta: API volta sozinha, sem reiniciar' ($rec -ge 0 -and -not $proc.HasExited) ("{0:N1} s depois do banco aceitar conexões; {1:N1} s desde o start" -f $rec, $sw.Elapsed.TotalSeconds)
  Check 'banco de volta: mesma sessão vale' ((Req GET '/api/v1/me').Status -eq 200) ''
  # O celular reenvia o mesmo comando (mesma chave) até receber resposta.
  $c1 = Req POST '/api/v1/customers' @{ name = $nameB; phone = '88999990000' } $keyB
  $c2 = Req POST '/api/v1/customers' @{ name = $nameB; phone = '88999990000' } $keyB
  Check 'reenvio depois da volta: gravado uma vez' ($c1.Status -eq 201 -and $c2.Status -eq 201 -and $c2.Replayed -and (Count-Customers $nameB) -eq 1) "1º $($c1.Status), 2º $($c2.Status) repetido=$($c2.Replayed)"

  # 3) API reinicia com sessões abertas.
  Check 'API não caiu durante as falhas do banco' (-not $proc.HasExited) ''
  Stop-Process -Id $proc.Id -Confirm:$false; $proc.WaitForExit()
  $sw = [Diagnostics.Stopwatch]::StartNew()
  $proc = Start-Api
  Check 'API reiniciada: sobe rápido' ($true) ("{0:N1} s" -f $sw.Elapsed.TotalSeconds)
  Check 'API reiniciada: mesma sessão vale' ((Req GET '/api/v1/me').Status -eq 200) ''
  $c3 = Req POST '/api/v1/customers' @{ name = $nameB; phone = '88999990000' } $keyB
  Check 'API reiniciada: reenvio continua sem duplicar' ($c3.Status -eq 201 -and $c3.Replayed -and (Count-Customers $nameB) -eq 1) "status $($c3.Status) repetido=$($c3.Replayed)"
} finally {
  if ((docker inspect -f '{{.State.Paused}}' delivery-db) -eq 'true') { docker unpause delivery-db | Out-Null }
  if ((docker inspect -f '{{.State.Running}}' delivery-db) -ne 'true') { docker start delivery-db | Out-Null }
  if ($proc -and -not $proc.HasExited) { Stop-Process -Id $proc.Id -Confirm:$false }
}
$results | Format-Table -AutoSize -Wrap | Out-String -Width 200
if ($results.Resultado -contains 'FAIL') { 'RESULTADO: FAIL'; exit 1 }
'RESULTADO: PASS'
