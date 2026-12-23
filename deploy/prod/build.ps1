# Monta as imagens de produção: delivery-api:<versão> e delivery-solver:<versão> (motor de rotas).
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

  # O rótulo guarda o commit dentro da imagem: a etiqueta pode ser trocada, ele não.
  $label = "org.opencontainers.image.revision=$version"
  docker build -f deploy/prod/api.Dockerfile --label $label -t "delivery-api:$version" deploy/prod
  if ($LASTEXITCODE -ne 0) { throw 'docker build da API falhou' }
  # Sem o cache das dependências, este baixa a base Python e o OR-Tools (fixados por digest e hash).
  docker build --label $label -t "delivery-solver:$version" solver
  if ($LASTEXITCODE -ne 0) { throw 'docker build do motor de rotas falhou' }
  "imagem: delivery-api:$version"
  "imagem: delivery-solver:$version"
} finally {
  Pop-Location
}
