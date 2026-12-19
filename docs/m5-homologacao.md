# M5 — Homologação

Iniciado em 2026-12-19. Escopo do prompt mestre (§26): segurança, isolamento, carga, resiliência, restauração, compatibilidade e acessibilidade. Também valem: §21 (backup criptografado e independente da falha; restauração testada em ambiente separado; RPO e RTO medidos contra as metas), §22 (evidência de carga, restauração e recuperação antes da publicação) e §24 (12 cenários críticos, Race Detector, fuzzing, `govulncheck`).

Fora do escopo homologado: o rastreamento do entregador (D-09) fica **desligado** (`DELIVERY_TRACKING_ENABLED` vazio) até a análise com advogado; é testado, mas não liberado.

Estados: PASS, FAIL, BLOCKED, NOT_RUN. BLOCKED e NOT_RUN não são aprovação.

## Inventário: os 12 cenários críticos (§24)

| # | Cenário | Estado | Evidência |
|---|---------|--------|-----------|
| 1 | Um tenant tenta consultar, relacionar, exportar ou receber dados de outro | PASS (consultar, relacionar, receber) / não se aplica (exportar: não há exportação ainda) | `TestCrossTenantIsolation`, `TestRouteSnapshotExclusionsAndIsolation`, `TestPublishRespectsTenantAndCourier`, `TestLAICorrectionsStayPrivatePerTenant`, isolamento nos testes HTTP de pagamento, assinatura e rastreamento |
| 2 | Dois despachantes atribuem a mesma entrega ao mesmo tempo | PASS | `TestConcurrentAssignment`, `TestConcurrentRouteApply` |
| 3 | Pedido cancelado enquanto a rota é calculada | PASS | `TestRoutePlanRejectedWhenOperationChanged` (caso "pedido cancelado") |
| 4 | Proposta tenta transferir entrega já coletada | PASS | `TestRoutePlanCannotTransferAssigned`, `TestReplanRejectedWhenCourierMoves`, `test_on_route_gets_no_new_job` |
| 5 | Conclusão offline conflita com cancelamento no servidor | PASS (pela regra atual) | Cancelar só é possível antes da coleta (`TestCancelBeforePickupPreservesHistory`); o conflito real é coleta/saída offline de pedido cancelado: `TestHTTPOfflineCourierSteps` e o teste de ponta a ponta `offlineQueue.e2e.test.ts` |
| 6 | Reenvios tentam repetir efeitos financeiros ou operacionais | PASS | `TestIdempotentAssignment`, reenvio nos testes de pagamento, caixa e pagamento do entregador, fila offline ("reenvio não repete") |
| 7 | Endereço muda com entrega em andamento | PASS | `TestAddressChangeKeepsOrderSnapshot`, `TestAddressProvenanceAndSnapshot` |
| 8 | Provedor geográfico devolve dado ausente ou trecho inacessível | PASS | `TestOSRMSpecialValues`, `TestOSRMRejectsBadReplies`, `test_unreachable_and_missing`, `test_return_without_path_drops` |
| 9 | Solver esgota o prazo sem provar inviabilidade | PASS | `TestPlannerDistinguishesOutcomes` (caso "prazo esgotado"), `TestSlowMatrixStillPlans`, `test_busy_answers_503_and_recovers` |
| 10 | Sessão revogada e comandos locais chegando depois | PASS | `TestRevokedSessionRejectsLateCommands`, `TestRevocationRacesWithCommand`, e2e "sessão encerrada" |
| 11 | Assinatura vence durante operação ativa | PASS | `TestHTTPSubscription` (o que está em andamento termina; pedido novo é recusado) |
| 12 | Restauração recupera dados e fluxos dentro das metas | PASS local / BLOCKED produção | Parte 1 abaixo |

## Inventário: os gates do M5

| Gate | Estado | O que falta |
|------|--------|-------------|
| Isolamento | PASS (testes acima) | repetir a suíte completa na versão candidata |
| Restauração | PASS local; BLOCKED produção | backup criptografado, fora da máquina, com RPO de 15 min: depende da hospedagem (D-10) |
| Segurança | PASS | Parte 3: ZAP com sessão (114 regras), teste de todas as rotas por perfil, varredura de segredos, fuzzing, `npm audit` 0, `govulncheck` 0 depois de atualizar para Go 1.27.5; 2 defeitos achados e corrigidos. `-race` NOT_RUN (sem compilador C; decisão do dono) |
| Carga | PASS nesta máquina | 3× a meta do piloto por 10 min: todas as leituras com p95 < 300 ms e todos os comandos com p95 < 500 ms, zero erro (Parte 2). Não vale como hardware de produção (D-10); tempo real (websocket) NOT_RUN |
| Resiliência | PASS nesta máquina | Parte 4: banco travado, banco parado e reinício da API com sessões abertas (`deploy/resilience-drill.ps1`, 2 rodadas PASS); 1 defeito achado e corrigido (banco travado prendia a API). Motor de rotas e mapas fora do ar: testes automáticos já existentes. Falta repetir no servidor real (D-10) |
| Compatibilidade | NOT_RUN | só há Chromium aqui; outros navegadores e celulares reais ficam com o dono, conforme a matriz de aparelhos (a decidir) |
| Acessibilidade | parcial | teclado, foco e rótulos conferidos por tela nos marcos anteriores; falta passada geral e leitor de tela (NOT_RUN em todos os marcos). axe-core seria pacote novo (pedir) |

Pendências herdadas (NOT_RUN dos marcos anteriores), a fechar ou aceitar na homologação:
- Telas com login real: pagamento do entregador, aviso de assinatura e mensagem 402, avisos de rota (M3), fila offline no app instalado, painel atualizando sozinho, rastreamento.
- Leitor de tela (todos os marcos); navegadores além do Chromium.
- GPS e rastreamento em celular real (bateria, dados, tela bloqueada).
- Imagem de contêiner do solver (baixa uma imagem Python; pedir autorização).
- Conferência de ruas e nomes por quem conhece Croatá.

## Parte 1: ensaio de restauração (2026-12-19)

Roteiro repetível: `deploy/restore-drill.ps1`. Faz `pg_dump` do banco `delivery`, restaura em `delivery_restore`, compara a contagem exata de cada uma das 31 tabelas, a versão do esquema, o RLS forçado (mesma regra do `TestAppRoleAndRLSConfiguration`) e o número de políticas e permissões do papel da aplicação. Depois apaga a cópia e o arquivo.

Resultado nesta máquina (banco de desenvolvimento, 21 MB, 5.071 linhas, cópia de 0,4 MB):
- 3 ensaios: PASS. Tempo total de 26 a 31 s (cópia 0,6–2,4 s; restauração 5–9 s; conferência 9–14 s).
- Na cópia: a API subiu em 0,6 s e o teste de ponta a ponta passou (4/4: login do dono e do entregador com as senhas restauradas, fila offline em ordem, reenvio sem repetir, coleta de pedido cancelado recusada, sessão encerrada). Os testes de RLS, isolamento entre estabelecimentos, fluxo piloto, assinatura e retenção também passaram contra a cópia.
- Prova negativa: com uma linha apagada da cópia de propósito, o roteiro acusa a diferença e termina em FAIL.

**RTO observado: cerca de 40 s** (restaurar, conferir, subir a API e confirmar os fluxos), só para este volume e nesta máquina. Não vale como medida de produção.

**RPO:** igual ao intervalo entre cópias, porque não há arquivamento contínuo (WAL). Com uma cópia por dia, o RPO seria de até 24 h, acima da meta proposta de 15 min. Chegar a 15 min exige arquivamento contínuo ou banco gerenciado com recuperação a um ponto no tempo, o que depende da hospedagem (D-10).

**Limites (BLOCKED para produção):**
- mesmo contêiner e mesmo disco da origem: não é independente da falha (§21);
- cópia sem criptografia e sem controle de acesso próprio;
- metas RPO 15 min / RTO 4 h ainda são **propostas** (M0), não aprovadas pelo dono.

## Parte 2: teste de carga (2026-12-19)
Gerador: `backend/cmd/loadtest` (Go, sem pacote novo). Ele só aceita uma base cujo nome começa com `delivery_load`, monta estabelecimentos fictícios (senha aleatória só na memória, nunca impressa) e cria as sessões pela mesma função de login da API, sem passar pelo limite por IP da rota HTTP. A API de carga é uma instância separada (porta 8093) com o motor de rotas e os mapas locais; rastreamento desligado.

Como repetir (resumo): criar `delivery_load` igual a `deploy/initdb` (extensão `postgis`, esquema `app` do `delivery_migrator`, `USAGE` para `delivery_app`), migrar com `cmd/migrate`, subir a API com `DELIVERY_APP_DSN` nessa base e rodar `loadtest -tenants 5 -couriers 9 -orders-per-hour 180 -duration 10m -out resultado.json`. Apagar a base no fim.

O que cada cliente simulado faz:
- despachante (1 por estabelecimento): painel a cada 15 s (pedidos, entregadores, rotas vigentes, pontos da porta); pedidos chegando ao acaso no ritmo pedido; cada pedido é marcado pronto e atribuído a um entregador disponível; proposta de rota a cada 5 min;
- entregador (9 por estabelecimento, 45 no total): tela a cada 20 s (tarefas, situação, aviso de rota, caixa, ganhos); coleta 1 min depois de atribuída, sai em seguida e conclui 3 min depois de sair.

Resultado (5 estabelecimentos × 9 entregadores, 180 pedidos/h, 10 min, 7.715 requisições, 12,9 por segundo): **PASS**, zero erro e zero conflito (409).

| Operação | n | p50 ms | p95 ms | p99 ms | máx ms |
|---|---|---|---|---|---|
| GET entregador: tarefas | 1.350 | 19 | 58 | 393 | 1.944 |
| GET entregador: ganhos | 1.350 | 20 | 38 | 63 | 1.576 |
| GET entregador: aviso de rota / caixa / situação | 1.350 cada | 15–16 | 29–31 | 44–49 | 79–309 |
| GET painel: pedidos | 200 | 18 | 58 | 506 | 1.196 |
| GET painel: entregadores / rotas / pontos da porta | 200–226 | 15–17 | 28–31 | 43–79 | 58–593 |
| POST criar pedido | 26 | 32 | 114 | 2.022 | 2.022 |
| POST atribuir | 26 | 26 | 102 | 442 | 442 |
| POST pedido pronto | 26 | 22 | 46 | 63 | 63 |
| POST entregador: coleta / saída / conclusão | 21 / 21 / 9 | 26–31 | 47–90 | 68–388 | 68–388 |
| POST proposta de rota (sem meta aprovada) | 10 | 342 | 949 | 949 | 949 |

Uso de recursos durante a carga (5 amostras): banco entre 10% e 37% de CPU e até 228 MiB de memória; motor de rotas e mapas quase parados (o cálculo de rota é curto e esporádico).

Limites e observações (não são aprovação de produção):
- máquina de desenvolvimento, com a API, o banco e o gerador no mesmo computador; o hardware de produção depende da D-10 e a carga precisa ser repetida lá;
- a cauda existe: picos isolados de 1,2 s a 2 s (p99 de "criar pedido" com só 26 amostras é o próprio máximo). As metas aprovadas são de p95; os picos ficam registrados para comparar no servidor real;
- um ensaio curto antes (2 estabelecimentos, 600 pedidos/h, 70 s, base recém-criada) teve p95 acima da meta em tarefas do entregador, painel de pedidos e criar pedido, com amostras de 9 a 21 requisições logo após a partida. Não se repetiu na rodada de 10 min; fica registrado;
- tempo real (websocket `/api/v1/events`) e envio de posição (rastreamento desligado) não entraram: NOT_RUN;
- a API registra como "erro interno" (500) uma requisição cancelada pelo próprio cliente no fim do ensaio (`context canceled`). Não afeta o usuário; vale ajustar o registro depois para não gerar alarme falso.

## Parte 3: segurança (2026-12-19)
Ferramentas liberadas pelo dono: `govulncheck`, `npm audit` e ZAP local. `-race`: NOT_RUN por decisão do dono (não há compilador C nesta máquina; a concorrência segue coberta pelos cenários de disputa no banco).

| Verificação | Resultado | Evidência |
|---|---|---|
| `govulncheck` v1.10.0 (compilado do cache local, sem baixar) | PASS após atualização | primeira varredura: 4 falhas da biblioteca padrão do go1.27.4 alcançáveis pelo código: GO-2026-7038 (`encoding/json`, memória com erros de JSON), GO-2026-7049 (`net/http`, proxy HTTPS com HTTP/2), GO-2026-7051 (`net/http`, CPU no IDNA; também em `golang.org/x/net` v0.63.0), GO-2026-7052 (`httputil`, CPU com muitos trailers). Todas corrigidas no go1.27.5 (e `x/net` v0.64.0). Com a liberação do dono, `toolchain go1.27.5` e `golang.org/x/net` v0.64.0 no `go.mod`; nova varredura: "No vulnerabilities found"; `go vet` e suíte inteira do backend ok |
| `npm audit` (frontend) | PASS | 0 vulnerabilidades |
| ZAP `zap-api-scan` com sessão de dono, sobre uma cópia descartável do banco (API na porta 8092) | PASS após correção | 114 regras PASS (injeção SQL, XSS, travessia de caminho, injeção de comando, XXE, SSTI e outras), 0 FAIL; 1 alerta: erro 500 com caractere nulo (corrigido, abaixo). Rotas de sair, revogar sessão e WebSocket fora da varredura (encerrariam a sessão usada) |
| Todas as rotas por perfil (`TestEveryRouteRequiresSessionAndRole`) | PASS após correção | percorre `httpapi.Routes` (inclusive rotas futuras): sem sessão → 401; entregador fora da lista dele → 403; auditor não escreve → 403. Mutações pegas: permissão do caixa aberta ao entregador; busca validando antes da sessão |
| Varredura de segredos no histórico do git | PASS | nenhuma chave, token ou arquivo `.local` versionado; só as senhas fixas do banco de desenvolvimento local (`dev_*_pw`), que não podem ser usadas em produção (M6) |
| Fuzzing do decodificador JSON (60 s) | PASS | 708.329 execuções; propriedade nova: objeto aceito nunca contém caractere nulo |
| Cabeçalhos e cookie | PASS (conferido) | `nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy: no-referrer`, `Cache-Control: no-store`, CSP `default-src 'none'`; cookie `HttpOnly` + `SameSite=Strict` (+ `Secure` fora de localhost); WebSocket confere a origem |
| Revisão das mudanças do M4 (financeiro, assinatura, tempo real, rastreamento) | PASS | cada rota nova tem permissão própria; rotas do entregador usam o usuário da sessão, nunca um ID do corpo; tabelas novas com RLS forçado (teste de guarda); tempo real exige origem permitida e sessão |

Defeitos achados e corrigidos:
1. **Caractere nulo virava erro 500** (achado pelo ZAP em `GET /customers?q=%00`; reproduzido também no corpo JSON e na busca de endereço). O banco recusa esse caractere em texto. Agora a API responde 422 em qualquer rota (URL) e em qualquer corpo JSON. Testes: `TestNULCharacterRejected` e o fuzzing; as duas proteções foram removidas de propósito e os testes falharam.
2. **Busca de endereço validava o texto antes da sessão:** sem login a resposta era 422 em vez de 401. Agora a sessão vem primeiro.

Observação aceita: nas rotas com corpo, um JSON malformado recebe 422 antes da checagem de sessão (o corpo é lido antes). Não revela dado nem toca o banco.

## Parte 4: resiliência (2026-12-19)
Roteiro: `deploy/resilience-drill.ps1` (PowerShell 7). Ele sobe uma API própria (porta 8092) ligada a uma cópia descartável do banco, feita por `deploy/restore-drill.ps1 -Keep`, e faz o seguinte:
1. pausa o contêiner do banco (banco **travado**: a conexão existe, mas não responde) e depois despausa;
2. para o contêiner (banco **fora do ar**: conexão recusada) e depois sobe de novo;
3. reinicia a API.

Em cada etapa ele confere quatro coisas:
- a resposta da API e o tempo que ela levou;
- se a mesma sessão continua valendo;
- se um comando recusado ficou de fora do banco;
- se o mesmo comando reenviado com a mesma `Idempotency-Key` é gravado uma vez só.

Atenção: o roteiro pausa e para o contêiner `delivery-db` inteiro, então o banco de desenvolvimento também fica fora do ar por alguns segundos.

**Defeito achado e corrigido:** com o banco travado, leituras e comandos ficavam presos por mais de 60 s sem resposta. Cada requisição presa segura uma conexão, e a API inteira travaria em pouco tempo. Com o banco fora do ar, as respostas eram 500, registradas como "erro interno".
- Correção: prazo de 15 s por requisição (`httpapi.Config.RequestTimeout`; o canal de tempo real tem prazos próprios). Prazo estourado ou banco recusando conexão agora respondem **503 com `Retry-After: 5`** e ficam registrados como aviso, não como erro interno. O app do entregador já tratava 5xx como "tentar de novo depois", com espera progressiva.
- Por que 15 s: o cálculo de rota usa no máximo cerca de 2 s mais a matriz de distâncias.
- Teste: `TestHungDatabaseAnswers503WithinDeadline`, com um "banco" falso que aceita a conexão e nunca responde. Retirar o prazo faz a API ficar presa; retirar o 503 devolve 500. Os dois casos foram pegos.

Resultado depois da correção (2 rodadas, todas as verificações PASS):

| Situação | Resultado |
|---|---|
| Banco travado | saúde responde 503 em ~2 s; leitura e comando respondem 503 em ~15 s (o prazo); nada é gravado; ao destravar, a API volta em menos de 0,1 s com a mesma sessão |
| Banco fora do ar | saúde, leitura e comando respondem 503 em menos de 30 ms; ao subir o banco, a API volta sozinha (0,1 a 0,5 s depois de o banco aceitar conexões; 1,5 a 2,3 s desde o start), sem reiniciar e com a mesma sessão |
| Reenvio depois da volta | o mesmo comando duas vezes: 201 e 201 marcado como repetido; uma linha só no banco |
| API reiniciada | sobe em 0,5 a 0,7 s; a mesma sessão continua valendo (sessões ficam no banco); o reenvio continua sem duplicar |
| Motor de rotas ou mapas fora do ar / lentos | coberto por testes automáticos já existentes: `TestBestOfSurvivesBadEngine`, `TestSlowMatrixStillPlans`, `TestOSRMRejectsBadReplies`, `TestPlannerDistinguishesOutcomes`; cliente lento no tempo real: `TestSlowClientIsDroppedWithoutBlocking`. Não repetido ao vivo nesta parte |

Limites: o banco e a API estão na mesma máquina, a rede não foi degradada (perda de pacotes, latência) e o tempo real com a API reiniciando não foi ensaiado ao vivo (o app reconecta sozinho; teste de unidade em `live.test.ts`). Tudo precisa ser repetido no servidor real (D-10).

## Decisões do dono (2026-12-19)
1. **D-10 (hospedagem):** decidir depois. O M5 segue no que dá para provar nesta máquina; backup de produção, criptografia e RPO real continuam **BLOCKED** até a decisão (dossiê em `docs/d10-hospedagem.md`).
2. **RPO 15 min / RTO 4 h:** aprovados (deixam de ser proposta). Para o RPO de 15 min será preciso cópia contínua do banco (WAL), o que depende da D-10.
3. **Meta de carga do piloto:** até 5 estabelecimentos, 60 pedidos por hora no pico e 15 entregadores na rua ao mesmo tempo, testado com folga de 3 vezes (180 pedidos por hora, 45 entregadores).
4. **Aparelhos:** entregador em Android com Chrome (aparelhos comuns dos últimos 2 anos); painel em Chrome ou Edge no computador. O dono testa no celular real. iPhone/Safari fora do piloto.

## Decisões pedidas ao dono (registro)
1. **D-10:** hospedagem e orçamento mensal (define backup fora da máquina, criptografia, RPO real e hardware para a carga).
2. Aprovar ou mudar **RPO 15 min / RTO 4 h**.
3. **Meta de carga do piloto:** pedidos por hora no pico, entregadores ao mesmo tempo, número de estabelecimentos.
4. **Matriz de aparelhos e navegadores** que precisam funcionar (§18).
