# D-09: rastreamento do entregador (dossiê para decisão)

**Situação:** aberto em 2026-12-16. Nada implementado. As bases legais abaixo são **pontos a validar com jurídico**, não conclusão (§20).

## Decisão do dono (2026-12-18)
1. **Finalidade:** o despachante ver no mapa quem está na rua; usar a posição real no replanejamento; e **o cliente acompanhar o pedido**. A parte do cliente vem depois das duas primeiras e exige desenho próprio (hoje não há tela de cliente): link por pedido, que expira, mostrando só a posição durante aquela entrega.
2. **Quando liga:** só da saída para uma entrega até a última conclusão. Nunca fora do turno.
3. **Retenção:** posição ao vivo é só a última; trajeto 30 dias, apagado automaticamente.
4. **LGPD:** desenvolver com dados de teste, com aviso na tela e acesso do entregador ao próprio histórico; **ligar em produção só depois da análise com advogado**.
5. **Intervalo (não perguntado, padrão provisório):** a cada 30 s ou 100 m; confirmar depois de medir bateria e dados num celular real.

## O que a diretriz já fixa (não depende de decisão)
- Rastreamento precisa de finalidade, quem acessa, janela de operação, intervalo, consumo de bateria e dados, e retenção definidos (§18).
- A tela mostra a hora, a precisão e a idade da última posição. **Sem atualização não quer dizer que ele está parado no último ponto** (§18).
- O app no navegador (PWA) **não garante** envio com a tela bloqueada ou o app em segundo plano; não prometer isso (§18, R-08). Envio contínuo exige o app Android (M7), depois de teste.
- "Consultar localização" é permissão própria (§10). Retenção definida por categoria, sem guardar para sempre (§20).
- Diferente do ponto da porta (M2): aquele é **um ponto por entrega, com toque do entregador**, para melhorar o endereço, guardado 180 dias se não for aceito, e não é rastreamento. Este é contínuo e exige regras próprias.

## Como está hoje
- Não há envio de posição. O painel estima a partida de quem está na rua pelo endereço da entrega (D-06), marcado como "estimado".
- O canal em tempo real (§17) já separa por estabelecimento e por entregador: um aviso de "posição nova" reaproveita isso.

## Decisões do dono (opções)
1. **Para que serve** (a finalidade limita todo o resto):
   - a) **o despachante ver onde está quem está na rua** e decidir atribuição e replanejamento — recomendado;
   - b) melhorar a previsão de chegada e a partida real no replanejamento (substitui o "estimado");
   - c) mostrar ao cliente final onde está o pedido: **fora da primeira versão** (não há tela de cliente, e abre outra exposição de dados).
2. **Quando liga:** só **entre a saída para uma entrega e a última conclusão** do turno — recomendado. Alternativa: toda a jornada. Nunca fora do turno.
3. **Intervalo:** a cada 30 s ou 100 m andados (o que vier primeiro) — recomendado. Ponto: ~2 KB por envio, perto de 5 MB por mês num turno de 6 h por dia. Bateria: com tela ligada o GPS pesa; medir no celular real antes de aprovar.
4. **Quem vê:** despachante, gerente e dono do estabelecimento, só posições do próprio estabelecimento, só a mais recente e o trajeto do dia. O entregador vê o que está sendo enviado (indicador na tela) e pode ver o próprio histórico.
5. **Retenção:** proposta:
   - posição ao vivo: só a última, substituída;
   - trajeto: **30 dias**, depois apagado automaticamente (como já é feito com os pontos da porta);
   - o que vira prova de entrega (ponto da conclusão) segue a retenção da entrega.
   Alternativa: 7 dias (mínimo) ou 90 dias (se o dono quiser tirar dúvida de reclamação mais antiga).
6. **Base legal (a validar com advogado):** se o entregador é empregado, contratado ou autônomo muda a análise. Candidatas: execução de contrato (LGPD art. 7º, V) ou legítimo interesse (art. 7º, IX, com teste de proporcionalidade, art. 10). Consentimento é frágil em relação de trabalho. Em qualquer caso: aviso claro na tela, finalidade escrita, direito de acesso do entregador (art. 18). **Recomendação:** registrar a análise com um advogado antes de ligar em produção; em desenvolvimento, só dados de teste.

## Riscos
- Uso para vigiar fora da finalidade (ex.: ver onde o entregador estava no intervalo): a janela da opção 2 e a permissão própria reduzem isso; toda consulta ao trajeto fica na auditoria.
- Tela mostrando posição velha como atual: sempre mostrar a idade ("há 4 min") e esmaecer depois de 2 min sem atualizar.
- Celular que fecha o app: o painel mostra "sem posição desde HH:MM", não a última como verdade.

## Não verificado (NOT_RUN)
- Consumo de bateria e dados num celular real.
- Comportamento com tela bloqueada nos celulares usados em Croatá (matriz de suporte do §18).

## Implementado (2026-12-19)
Feito com dados de teste. **Desligado por padrão:** a API só aceita e mostra posições com `DELIVERY_TRACKING_ENABLED=1` (ligado só no ambiente de desenvolvimento). Em produção, ligar só depois da análise com advogado (decisão 4).

- **Janela, conferida no servidor:** a posição só é aceita se o entregador do usuário logado tem entrega a caminho (`in_transit`). Coletada sem sair, ou depois da última conclusão: recusada (409). O entregador vem sempre da sessão, nunca do corpo.
- **Envio no aparelho:** só com entrega a caminho, a cada 30 s ou 100 m (provisório). Para sozinho quando não há mais entrega a caminho. A posição **não** entra na fila offline: reenviada depois pareceria atual. O aviso na tela diz para que serve e que só funciona com a tela aberta.
- **Guardado:** cada ponto com a hora do servidor (`received_at`, imposta pelo banco) e a do aparelho só como informação. "Ao vivo" é o ponto mais recente, sem tabela à parte. Pontos com menos de 10 s do anterior são ignorados.
- **Retenção:** `go run ./cmd/purge-positions` (papel migrator, uma vez por dia) apaga o que passou de 30 dias. A política do banco só deixa apagar o que já venceu e exige a marca de limpeza. A aplicação não apaga nem altera pontos.
- **Quem vê:** dono, gerente e despachante (`location.read`) veem a última posição de quem está a caminho agora, com a idade ("há 4 min"); depois de 2 min sem atualização o ponto fica cinza e a tela diz "sem atualização desde HH:MM". Quem não está a caminho não aparece, e a posição mostrada é só da viagem atual (recebida depois da coleta): numa viagem nova, aparece "sem posição ainda" até chegar o primeiro ponto, nunca o ponto de ontem. O entregador vê o próprio trajeto por dia ("Ver meu trajeto"), mesmo com o rastreamento desligado.
- **Replanejamento:** a rota de quem está na rua parte da posição real (`start: live`) se ela tem menos de 2 min e é posterior à coleta do que ele leva; senão, volta para a partida estimada de antes.

**Provisório (sem decisão do dono):** intervalo 30 s / 100 m; 2 min para considerar a posição velha; 10 s entre pontos. O despachante **não** vê o trajeto do dia, só a última posição (menos exposição; a decisão 4 do dossiê permitia o trajeto do dia, a confirmar).

**Fica para depois:** o link do cliente para acompanhar o pedido (decisão 1, com desenho próprio).

**Verificado:** testes de integração (janela, chave desligada, permissões, isolamento entre estabelecimentos, rajada, hora do servidor, trajeto só do próprio entregador, retenção pela política, partida real no replanejamento) com 14 mutações pegas (10 no código, 4 no banco). Mudar só a política de DELETE da limpeza não muda nada, porque o banco também aplica a política de leitura ao apagar; por isso as mutações das políticas mudam as duas juntas. Testes da regra do aparelho (inclusive "GPS só com rastreamento ligado e entrega a caminho") com 5 mutações pegas. O service worker nunca guarda respostas da API, então posição velha não volta do cache; telas do entregador e do despachante no navegador com dados simulados, inclusive 375 px sem rolagem lateral.

**NOT_RUN:** celular real (bateria, dados, tela bloqueada); telas com login real; o agendamento diário do `purge-positions`.
