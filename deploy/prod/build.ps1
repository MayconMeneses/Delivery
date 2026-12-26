# Monta as imagens de produção: delivery-api, delivery-web (HTTPS e painel) e delivery-solver (motor de rotas)
# com a etiqueta <versão>, e delivery-db (banco e backup) com a etiqueta do conteúdo de deploy/prod/db.
# A versão é o commit atual (curto); com alterações não commitadas o build é recusado, para que
# a imagem no ar sempre corresponda a um commit do repositório (artefato revisado, M6).
#
# Uso (na raiz do projeto): pwsh -File deploy/prod/build.ps1 [-AllowDirty]
param([switch]$AllowDirty)
$ErrorActionPreference = 'Stop'
$root = Resolve-Path "$PSScriptRoot\..\.."
Push-Location $root
try {
  $dirty = git status --porcelain
  if ($dirty -and -not $AllowDirty) { throw "há alterações não commitadas; commite antes (ou use -AllowDirty só para teste local)" }
  $version = (git rev-parse --short=12 HEAD).Trim()
  if ($dirty) { $version += '-dirty' }

  $out = Join-Path $PSScriptRoot 'build'
  New-Item -ItemType Directory -Force $out | Out-Null
  $env:CGO_ENABLED = '0'; $env:GOOS = 'linux'; $env:GOARCH = 'amd64'
  Push-Location backend
  try {
    go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$out/delivery-api" ./cmd/api
    if ($LASTEXITCODE -ne 0) { throw 'build da API falhou' }
    go build -trimpath -ldflags '-s -w' -o "$out/delivery-migrate" ./cmd/migrate
    if ($LASTEXITCODE -ne 0) { throw 'build do migrador falhou' }
    go build -trimpath -ldflags '-s -w' -o "$out/delivery-tenant" ./cmd/tenant
    if ($LASTEXITCODE -ne 0) { throw 'build do cadastro de estabelecimento falhou' }
    go build -trimpath -ldflags '-s -w' -o "$out/delivery-cleanup" ./cmd/cleanup
    if ($LASTEXITCODE -ne 0) { throw 'build da limpeza diária falhou' }
  } finally {
    Pop-Location
    Remove-Item Env:CGO_ENABLED, Env:GOOS, Env:GOARCH
  }

  # O rótulo guarda o commit dentro da imagem: a etiqueta pode ser trocada, ele não.
  $label = "org.opencontainers.image.revision=$version"
  docker build -f deploy/prod/api.Dockerfile --label $label -t "delivery-api:$version" deploy/prod
  if ($LASTEXITCODE -ne 0) { throw 'docker build da API falhou' }
  # Sem o cache das dependências, este baixa a base Python e o OR-Tools (fixados por digest e hash).
  docker build --label $label -t "delivery-solver:$version" solver
  if ($LASTEXITCODE -ne 0) { throw 'docker build do motor de rotas falhou' }
  Push-Location frontend
  try { npm run build; if ($LASTEXITCODE -ne 0) { throw 'build do painel falhou' } } finally { Pop-Location }
  $dist = Join-Path $PSScriptRoot 'web/dist'
  if (Test-Path $dist) { Remove-Item -Recurse -Force $dist }
  Copy-Item -Recurse frontend/dist $dist
  docker build --label $label -t "delivery-web:$version" deploy/prod/web
  if ($LASTEXITCODE -ne 0) { throw 'docker build do proxy falhou' }

  # O banco tem etiqueta própria: publicar uma versão da API não deve reiniciar o Postgres.
  $dbDirty = git status --porcelain -- deploy/prod/db
  $dbVersion = if ($dbDirty) { 'dev-dirty' } else { (git rev-parse HEAD:deploy/prod/db).Substring(0, 12) }
  docker build --label "org.opencontainers.image.revision=$dbVersion" -t "delivery-db:$dbVersion" deploy/prod/db
  if ($LASTEXITCODE -ne 0) { throw 'docker build do banco falhou' }
  "imagem: delivery-api:$version"
  "imagem: delivery-web:$version"
  "imagem: delivery-db:$dbVersion"
  "imagem: delivery-solver:$version"
} finally {
  Pop-Location
}
