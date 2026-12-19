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
| Segurança | NOT_RUN nesta rodada | `govulncheck` de novo; `-race` (precisa de compilador C no Windows); revisão de segurança das mudanças do M4; `npm audit` (envia a lista de pacotes ao registro do npm) |
| Carga | BLOCKED | meta de carga do piloto (pedidos por hora no pico, entregadores, estabelecimentos) a decidir; gerador em Go sem pacote novo; medir nesta máquina não vale como hardware de produção |
| Resiliência | parcial | já testado: solver lento ou fora, OSRM fora, cliente lento no tempo real. Falta: banco caindo e voltando com a API no ar, reinício da API com sessões abertas |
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
