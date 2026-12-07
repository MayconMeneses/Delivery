# D-03: provedor de mapas e geocodificação (dossiê para decisão)

**Decisão do dono em 2026-12-07: Geoapify** (opção recomendada abaixo).

Levantado em 2026-12-07, lendo as páginas oficiais no navegador. Preços em dólar e sujeitos a mudança; conferir de novo antes de contratar. Região inicial: Croatá-CE (município pequeno, área rural grande).

## O que o sistema precisa
1. **Mapa (imagem de fundo)** para o marcador manual e para conferir pontos. Hoje o painel só tem um link externo.
2. **Geocodificação/autocomplete** como complemento da base própria (LAI), só quando ela não achar resultado forte (§13).
3. **Guardar coordenadas** no endereço e reaproveitar a base entre clientes e pedidos: é o centro da LAI.

## Fatos confirmados nas fontes

### Google Maps Platform
Fonte: developers.google.com/maps/billing-and-pricing/pricing (lista global; existe lista separada só para a Índia, nenhuma para o Brasil).

| SKU | Gratuito por mês | Preço por 1.000 (até 100 mil) |
|---|---|---|
| Geocoding | 10.000 | US$ 5,00 |
| Autocomplete Requests | 10.000 | US$ 2,83 |
| Autocomplete sem Place Details, por sessão | 5.000 | US$ 17,00 |
| Dynamic Maps (carga de mapa) | 10.000 | US$ 7,00 |
| Static Maps | 10.000 | US$ 2,00 |
| Compute Route Matrix Essentials | 10.000 | US$ 5,00 |

Termos específicos (cloud.google.com/maps-platform/terms/maps-service-terms, versão de 24/11/2026), seção 6 (Geocoding API):
- 6.2: resultado do Geocoding **não pode ser usado junto com mapa que não seja do Google**.
- 6.3.1: latitude e longitude podem ficar em cache **por até 30 dias**, depois apagadas.
- 6.3.2: guardar por tempo indeterminado só para a função voltada ao próprio usuário final, **isolado por usuário e sem uso entre vários usuários**, e não como substituto de nova chamada.
- Regras iguais de "não usar com mapa de outro fornecedor" aparecem para Directions, Distance Matrix e Geocoder do Android.

### OpenStreetMap (serviços públicos da fundação)
- Nominatim público (operations.osmfoundation.org/policies/nominatim): **autocomplete não é permitido**; no máximo 1 requisição por segundo; a política pode mudar e o acesso pode ser retirado, e serviços comerciais devem contar com isso.
- Servidores públicos de mapa (operations.osmfoundation.org/policies/tiles): sem garantia nem SLA; exigem atribuição visível e identificação do aplicativo; proíbem baixar em massa ou pré-carregar; serviços comerciais **podem perder o acesso a qualquer momento**.
- Dados do OSM (licença ODbL, resumo em opendatacommons.org): atribuição obrigatória; quem usar publicamente uma base **adaptada** precisa oferecê-la sob a mesma licença. Onde passa a linha entre "base derivada" e "trabalho produzido" só o texto completo da licença diz (não foi lido).

### Fornecedores comerciais com dados OSM
- **Geoapify** (geoapify.com/pricing): grátis com 3.000 créditos/dia, **uso comercial em produção permitido** dentro da cota e com atribuição; pago a partir de US$ 59/mês (10.000 créditos/dia). 1 requisição simples = 1 crédito.
- **LocationIQ** (locationiq.com/pricing): grátis com 5.000 requisições/dia e "uso comercial limitado"; plano comercial a partir de US$ 45/mês.
- Não verificado: regras de armazenamento permanente de resultados nesses dois, e os preços da MapTiler (a página não foi lida).

### Não medido (NOT_RUN)
- Quantas ruas de Croatá existem hoje no OpenStreetMap: a consulta pública (Overpass) recusou o pedido (HTTP 406). Não foi feita outra tentativa.
- Qualidade real de qualquer fornecedor em Croatá: precisa de teste com endereços reais, depois de escolher.

## Leitura para o nosso caso
- **Google tudo-em-um** (mapa + geocoding + autocomplete): no volume de um município pequeno, provavelmente cabe na faixa gratuita. Mas os termos **chocam com a LAI**: coordenada do Google só 30 dias, ou guardada por usuário e sem reaproveitar entre clientes; e obriga a usar o mapa do Google. O ponto salvo pelo entregador e o marcador confirmado por uma pessoa são dados nossos; o resultado do Google não é. Antes de escolher esse caminho é preciso consultar um advogado sobre o item 6.3.2.
- **OSM público**: não serve para produção (autocomplete proibido, acesso pode ser retirado).
- **Fornecedor OSM comercial** (Geoapify ou LocationIQ): sem a trava de "só mapa do Google"; tem camada grátis que permite uso comercial (Geoapify). Falta confirmar o direito de guardar resultados para sempre e checar a cobertura em Croatá.

## Recomendação
1. **Agora:** mapa de fundo de um fornecedor OSM comercial (Geoapify na camada grátis) só para o **marcador manual** e para conferir os pontos da porta. Sem geocodificação externa por enquanto: a base própria + ponto da porta + marcador já dão precisão de porta sem custo por busca.
2. **Depois de ~30 dias de uso:** olhar o quadro "Qualidade dos endereços". Se muitos endereços ficarem "sem localização" ou "digitados à mão", ligar o autocomplete do mesmo fornecedor como complemento (já existe a interface `lai.Provider`), com orçamento por estabelecimento.
3. **Google** só se o dono preferir pagar por cobertura melhor e aceitar as regras de cache, com parecer jurídico.

**O que preciso do dono:** escolher entre (a) recomendação acima com Geoapify, (b) Google tudo-em-um, ou (c) adiar mapa e seguir só com base própria. Criar conta e chave no fornecedor escolhido é com o dono (não crio contas).
