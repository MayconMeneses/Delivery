# Prepara o mapa das rotas no volume delivery-osrm-data. Rodar de novo para atualizar; depois:
#   docker compose -f deploy/docker-compose.yml --profile rotas up -d --force-recreate osrm
# Dados: © contribuidores do OpenStreetMap, licença ODbL.
#
# Padrão: só as vias de um retângulo (Croatá-CE e arredores, ~66 × 66 km), baixadas do
# Overpass: poucos MB e ~100 MB de memória. -Arquivo: um .osm.pbf já baixado e conferido (por
# exemplo o Nordeste da Geofabrik, 430 MB). ATENÇÃO: o Nordeste inteiro esgotou a memória do
# Docker no ambiente de desenvolvimento; só em servidor com folga.
param(
  [string]$Arquivo,
  [string]$Area = '-4.75,-41.25,-4.15,-40.65', # sul,oeste,norte,leste
  [string]$Memoria = '1500m'
)
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true
$img = 'ghcr.io/project-osrm/osrm-backend@sha256:e1929ae2818226284d7ef007329098a30851c11528ab3712bc9c8d68da78278b'
$vol = 'delivery-osrm-data'

$dir = Join-Path $env:TEMP "delivery-osrm-$([guid]::NewGuid())"
New-Item -ItemType Directory $dir | Out-Null
try {
  if ($Arquivo) {
    $entrada = 'entrada.osm.pbf'
    Copy-Item $Arquivo (Join-Path $dir $entrada)
  } else {
    if ($Area -notmatch '^-?\d+(\.\d+)?(,-?\d+(\.\d+)?){3}$') { throw 'Area inválida' }
    $entrada = 'entrada.osm'
    $q = "[out:xml][timeout:180];(way[highway]($Area);>;relation[type=restriction]($Area););out meta;"
    # Sem "Accept" o Overpass pode recusar (406); --retry cobre a fila cheia (429/504).
    curl.exe -fsS --max-time 300 --retry 3 --retry-delay 30 -A 'delivery-osrm-prep/1.0' -H 'Accept: */*' -o (Join-Path $dir $entrada) `
      --data-urlencode "data=$q" https://overpass-api.de/api/interpreter
    if (-not (Select-String -Path (Join-Path $dir $entrada) -Pattern '<way ' -Quiet)) { throw 'o Overpass não devolveu vias' }
  }

  docker volume create $vol | Out-Null
  # Copia para dentro do volume: ler direto da pasta do Windows é lento.
  docker run --rm -v "${vol}:/data" -v "${dir}:/entrada:ro" $img sh -c "rm -f /data/*; cp /entrada/$entrada /data/"

  # Teto de memória (sem troca para o disco): o processamento não pode derrubar os outros contêineres.
  $base = @('run', '--rm', '--memory', $Memoria, '--memory-swap', $Memoria, '-v', "${vol}:/data",
    '-v', "$(Join-Path $PSScriptRoot 'delivery.lua'):/opt/delivery.lua:ro", $img)
  docker @base osrm-extract -t 2 -p /opt/delivery.lua -o /data/mapa.osrm "/data/$entrada"
  # CH (o compose sobe com --algorithm ch): mais rápido que o MLD para matrizes.
  docker @base osrm-contract -t 2 /data/mapa.osrm
  docker run --rm -v "${vol}:/data" $img rm -f "/data/$entrada"
  'mapa pronto'
} finally {
  Remove-Item -Recurse -Force $dir
}
