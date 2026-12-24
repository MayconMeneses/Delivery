# D-13: sugestão da taxa de entrega

**Situação:** aberto em 2026-12-24, aguardando decisão. Nada implementado.

## O que já está decidido
- D-07, decisão 3 (2026-12-18): a taxa **continua digitada no pedido, com sugestão por tabela de bairros**. A tabela ainda não foi feita. Escolher distância aqui muda aquela decisão.
- O sistema sugere; o valor que vale é o gravado no pedido, em centavos. Mudar a tabela não muda pedidos já feitos.
- Não confundir com o pagamento do entregador (D-07, decisão 1), que é outra conta.

## Como está hoje
- A taxa é digitada em cada pedido; em branco, vale zero, sem aviso.
- O bairro do endereço é texto livre; a base de ruas de Croatá já traz bairros, distritos e localidades.

## O que os dados de Croatá mostram
Distância de carro pelas ruas (só ida), de um ponto de exemplo na sede até o ponto central de cada rua da base. **Não é o endereço real da loja, e são ruas, não clientes.**

- Das 256 ruas, 172 têm localização. As outras 84 (33%) não têm: nelas só há distância se alguém marcar a porta no mapa.
- Das 172: 50 ficam a até 2 km, 73 a até 5 km, 113 a até 10 km, 157 a até 20 km; a mais longe, a 28 km.
- O caminho pelas ruas é, na mediana, 1,28 vez a linha reta.

| Lugar | Ruas | Distância (menor a maior) |
|---|---|---|
| Centro | 39 | 1,1 a 3,8 km |
| Caroba | 25 | 1,3 a 2,4 km |
| Lagoa da Cruz | 10 | 5,0 a 9,0 km |
| Barra do Sotero | 15 | 8,1 a 10,8 km |
| Betânia | 21 | 8,2 a 15,6 km |
| São Roque | 12 | 12,1 a 13,6 km |
| Repartição | 8 | 14,5 a 16,8 km |
| Santa Tereza | 13 | 21,0 a 24,7 km |

Os lugares quase sempre separam bem as distâncias. A exceção maior é Betânia, em que a rua mais longe fica a quase o dobro da mais perto.

## Escolhas do dono
1. **Base da sugestão:**
   - a) **tabela por bairro ou localidade** (recomendado; mantém a D-07): a loja escreve um preço para cada lugar que atende. Funciona sem localização no mapa e é fácil de explicar ao cliente. Custo: preencher a tabela, e um lugar grande tem preço único;
   - b) **faixas de distância** (ex.: até 2 km, até 5 km, até 10 km): poucas linhas e serve para qualquer lugar. Depende da loja e do cliente localizados no mapa; com ponto aproximado, quem mora perto do limite pode cair na faixa errada;
   - c) **as duas**: a tabela primeiro e, para lugar fora dela, a faixa. Mais completa, com mais trabalho e mais regras para explicar.
2. **Quando não há sugestão** (lugar fora da tabela, ou sem localização): a) campo vazio com aviso, e quem atende digita (recomendado); b) taxa padrão da loja; c) não deixar criar o pedido.
3. **Quem pode mudar o valor sugerido:** a) quem cria o pedido, e o sistema guarda o sugerido e o cobrado (recomendado); b) só gerente e proprietário.
4. **Entrega grátis a partir de um valor do pedido:** a) deixar para depois (recomendado); b) incluir agora.

## Em qualquer opção
- Só proprietário e gerente mudam a tabela, com registro de quem mudou e quando.
- Taxa em branco deixa de virar zero em silêncio: grátis passa a ser escolha escrita (0,00).
- Nenhum valor de exemplo vem preenchido: os preços são da loja.
