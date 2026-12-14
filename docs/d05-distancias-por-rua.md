# D-05: distâncias e tempos pelas ruas (dossiê para decisão)

**Situação:** decidido em 2026-12-11: **OSRM próprio** (download autorizado pelo dono). Instalado e ligado em 2026-12-14; ver "Instalação e medições" no fim.

Levantado em 2026-12-10 nas fontes oficiais citadas. Preços em dólar, sujeitos a mudança.

## O problema, medido em Croatá
Hoje o sistema usa linha reta × 1,4. Comparação com o menor caminho nas vias do OpenStreetMap, entre ruas e localidades do IBGE (25 pontos por amostra, 570 a 592 trechos):

| Área | Caminho real ÷ linha reta (mediana) | 10% piores trechos a partir de | Estimativa atual erra mais de 20% em |
|---|---|---|---|
| Sede | 1,17 | 1,36 | 52% dos trechos |
| Fora da sede | 1,30 | 2,04 | 35% |
| Município inteiro | 1,22 | 1,69 | 40% |

Na sede a estimativa quase sempre exagera; fora dela há trechos com 2 a 3 vezes a linha reta.

## O mapa aberto cobre Croatá?
Sim, para o que dá para medir daqui:
- Sede: 186 vias, 54 km; 27 vias de mão única.
- Das 206 posições do IBGE na nossa base, 199 (97%) ficam a até 100 m de uma via do mapa; a pior, a 264 m. Essas posições já são arredondadas em ~100 m.
- Nenhum trecho das amostras ficou sem caminho.
- **Não medido:** se as mãos e o estado das estradas de terra estão certos (só quem conhece a cidade confere) e o efeito de chuva.

## Opções

| | OSRM próprio | Geoapify | Google Routes | Mapbox |
|---|---|---|---|---|
| Custo | Sem cobrança por uso; ocupa memória do servidor | Grátis até 3.000 créditos/dia; depois US$ 59/mês (10.000/dia) | Moto: US$ 15 por 1.000 trechos, 1.000 grátis/mês. Carro: US$ 5, 10.000 grátis | Não apurado |
| Custo de 10 entregas (11 × 11 trechos) | 0 | 110 créditos: até 27 cálculos/dia, dividindo a cota com o mapa | 121 trechos | Não apurado |
| Coordenada do cliente sai do sistema | **Não** | Sim | Sim | Sim |
| Combina com o nosso mapa | Sim | Sim | **Não** (termo 20.2) | Não apurado |
| Moto | Não de fábrica; usa perfil de carro | Não confirmado | Sim, inclusive no Brasil | Não: carro, a pé e bicicleta |
| Trânsito | Não | Aproximado | Sim (não detalhado aqui) | Sim, só carro |
| Se cair | Volta à linha reta | Volta à linha reta | Volta à linha reta | — |

Observações:
- **Google fica de fora:** o item 20.2 dos termos proíbe usar o resultado junto com mapa que não seja do Google, e o nosso é Geoapify/OSM.
- **Geoapify:** máximo de 1.000 trechos por chamada (31 entregas + saída); acima disso, dividir. Os termos lidos não falam em guardar resultados da matriz. A cota é flexível ("soft").
- **OSRM:** licença permissiva, versão de 01/11/2026 (v26.11.0). Imagem de contêiner de 128 MB e mapa do Nordeste de 426 MB (Geofabrik, atualizado todo dia). Devolve metros e segundos. A documentação só dá memória para o mapa-múndi; o consumo do Nordeste será medido ao instalar. Dados OSM exigem o crédito que o mapa já mostra.
- **Valhalla** (3.9.3, MIT) é alternativa ao OSRM; não detalhada.
- Não lidos (página não abriu): openrouteservice, HERE.

## Recomendação
**OSRM próprio.** O mapa aberto cobre bem Croatá, não há custo por cálculo, o endereço do cliente não sai do sistema e cada cidade nova usa o mesmo mapa. O encaixe já existe (`MatrixProvider`); se o serviço cair, o sistema volta à linha reta, com o aviso na tela.

O lado ruim é mais um serviço para manter no servidor e atualizar o mapa de tempos em tempos. Reserva: Geoapify, cuja conta já existe.

**O que preciso do dono:** autorizar o download de ~554 MB (imagem 128 MB + mapa 426 MB).

## Instalação e medições (2026-12-11 a 2026-12-14)
- **Mapa do Nordeste inteiro: não serve no ambiente de desenvolvimento.** O processamento passou do teto de memória do Docker. Só tentar num servidor com folga.
- **Usado: só as vias de Croatá e arredores** (retângulo de ~66 × 66 km), baixadas do Overpass por `deploy/osrm/preparar-mapa.ps1`. Pico de memória no preparo: 104 MB. Mapa pronto: 19 MB. Serviço rodando: 16 a 41 MiB (teto de 512 MiB no compose).
- **Algoritmo CH, não MLD:** mesmos resultados (40.401 pares, diferença máxima de 0,1 m) e mais rápido para matrizes. Tabela de 201 pontos: ~0,8 s nesta máquina compartilhada. A medição variou até 10 vezes entre rodadas, então os números são indicativos.
- **Tempo:** a matriz usa o mesmo prazo de 2 s do planejamento. Se o OSRM não responder em 0,8 s, a proposta usa a linha reta e a tela avisa. Nas maiores (~200 entregas) isso pode acontecer, como previsto.
- **Estradas de terra:** o perfil de carro padrão ignora `highway=track` (~1.100 km em volta de Croatá); `deploy/osrm/delivery.lua` as inclui a 15 km/h.
- **Cobertura:** as 34 localidades reais de Croatá na base ficam a até 2 km de uma via (mediana: 31 m); não há par sem caminho.
- **Arredondamento:** dois pontos no mesmo lugar da via podem vir com distância -1; o sistema trata como 0. Valores mais negativos são recusados.
- **Verificado na API:** com o OSRM ligado, proposta "pelas ruas" (3 paradas, 4,8 km, OR-Tools). Com ele desligado, a proposta continua saindo, em linha reta (4,0 km), e um aviso vai para o registro.
- **Pendente:** conferir os dois avisos na tela (precisa de login do dono) e conferir com quem conhece a cidade as mãos e as estradas de terra.

## Fontes
- geoapify.com/pricing, geoapify.com/pricing-details, geoapify.com/terms-and-conditions, apidocs.geoapify.com/docs/route-matrix
- developers.google.com/maps/billing-and-pricing/pricing, .../routes/usage-and-billing, .../routes/coverage-two-wheeled; cloud.google.com/maps-platform/terms/maps-service-terms (item 20)
- docs.mapbox.com/api/navigation/matrix
- github.com/Project-OSRM/osrm-backend (versões, docs/http.md), ghcr.io/project-osrm/osrm-backend (tamanho), download.geofabrik.de/south-america/brazil/nordeste.html
- OpenStreetMap via Overpass, dados de 2026-12-11 01:43 UTC (contribuidores do OpenStreetMap, ODbL)
