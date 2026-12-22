# Monta a imagem de produção da API: delivery-api:<versão>.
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
  } finally {
    Pop-Location
    Remove-Item Env:CGO_ENABLED, Env:GOOS, Env:GOARCH
  }

  docker build -f deploy/prod/api.Dockerfile -t "delivery-api:$version" deploy/prod
  if ($LASTEXITCODE -ne 0) { throw 'docker build falhou' }
  "imagem: delivery-api:$version"
} finally {
  Pop-Location
}
