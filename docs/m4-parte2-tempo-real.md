# M4, parte 2: tempo real (§17)

O painel e a tela do entregador hoje só se atualizam por consulta a cada 15–20 s. Esta parte avisa as
telas na hora em que algo muda, sem tirar do banco o papel de fonte da verdade.

## Decisões
- **WebSocket**, como manda a tabela de stack, com `golang.org/x/net/websocket`. O módulo já era
  dependência do projeto e estava no cache local; o build foi conferido sem baixar nada (`GOPROXY=off`).
- **Eventos são avisos, não dados.** O evento diz o que mudou (entidade, id, ação); a tela busca os dados
  pela API de sempre. Permissões e RLS continuam sendo o único caminho até os dados. Evento repetido
  ou fora de ordem só causa uma recarga a mais.
- **Origem dos eventos: o registro de auditoria.** Todo comando que muda algo já grava `audit_log` na
  mesma transação. Um gatilho nessa tabela chama `pg_notify`, e o PostgreSQL só entrega o aviso se a
  transação confirmar: comando desfeito não avisa ninguém. Isso substitui um outbox completo porque nada
  depende de o aviso chegar. Quem perde avisos (queda da conexão, reinício da API) recebe `resync` e
  recarrega tudo, e a consulta periódica continua como rede de segurança (mais lenta com o canal ativo).
- Só entram entidades da operação: pedido, entrega, entregador, rota, plano de rotas, cliente, endereço,
  observação de endereço. Sessões e cadastro de usuários não geram aviso.

## Requisitos
| ID | Requisito | Aceite | Evidência |
|---|---|---|---|
| RQ-RT-01 | Canal autorizado | sem sessão → 401; origem fora da lista → 403; o estabelecimento vem da sessão, nunca do cliente | cenários HTTP |
| RQ-RT-02 | Isolamento | estabelecimento A nunca recebe aviso do B; entregador só recebe avisos das entregas em que ele aparece (antes ou depois da mudança) e dos planos de rota | cenários + mutações |
| RQ-RT-03 | Só o que foi confirmado | comando desfeito não gera aviso | cenário |
| RQ-RT-04 | Expiração | sessão revogada ou vencida fecha o canal na próxima conferência (60 s; menor nos testes) | cenário + mutação |
| RQ-RT-05 | Ressincronização | ao conectar e depois de o servidor perder a escuta do banco, o cliente recebe `resync` e recarrega | cenário |
| RQ-RT-06 | Robustez | cliente lento é desconectado sem travar os outros; mensagem do cliente com mais de 1 KiB fecha o canal; sinal de vida a cada 25 s; prazos de escrita | testes do hub |
| RQ-RT-07 | Telas | painel e entregador recarregam ao receber aviso (com espera curta para juntar avisos); reconexão com espera crescente; consulta a cada 60 s com o canal ativo e no intervalo de hoje sem ele | testes + navegador |

## Formato do evento
`{"v":1,"id":<id da auditoria>,"type":"order.created","entity":"order","entity_id":"…","at":"…"}`,
mais `{"v":1,"type":"resync"}` e `{"v":1,"type":"ping"}`. O id da auditoria identifica o evento e
correlaciona com o histórico.

## Como ficou (2026-12-15)
- Banco: migração `00010_live_events.sql` (gatilho em `audit_log` → `pg_notify('delivery_events')`).
  O cancelamento de entrega passou a registrar o entregador na auditoria, para ele ser avisado.
- Servidor: `internal/live` (distribuição por estabelecimento e por entregador, limite de 5 conexões por
  pessoa, 64 avisos pendentes por conexão, escuta do banco com reconexão e `resync`) e
  `internal/httpapi/live.go` (`GET /api/v1/events`: origem, sessão, conferência periódica, sinal de vida,
  prazos próprios depois do upgrade). Contrato em `api/openapi.yaml`.
- Telas: `frontend/src/lib/live.ts` (uma conexão por aba, reconexão com espera crescente e sorteio,
  derruba a conexão depois de 60 s sem nada) e `useLive` no painel e na tela do entregador. Proxy do
  Vite com `ws: true`.

## Resultado das verificações
| ID | Estado | Evidência |
|---|---|---|
| RQ-RT-01 | PASS | `TestHTTPLiveEvents` (sem sessão 401, outra origem 403, sem origem 403); mutação da origem pega; pelo proxy do Vite, origem de outro site recusada |
| RQ-RT-02 | PASS | `TestHTTPLiveEvents` + `TestPublishRespectsTenantAndCourier`; mutações pegas: filtro de estabelecimento, filtro de entregador, entregador no cancelamento |
| RQ-RT-03 | PASS | cenário "comando desfeito não avisa" |
| RQ-RT-04 | PASS | cenário de revogação (canal fecha); mutação pega |
| RQ-RT-05 | PASS | cenário que derruba a escuta do banco e recebe `resync`; `resync` ao conectar |
| RQ-RT-06 | PASS | testes do hub (cliente lento, limite por pessoa); binário real: conexão mantida 73 s (prazos de 15/30 s do servidor não a derrubam), sinal de vida aos 25 e 50 s. Limite de 1 KiB por mensagem do cliente configurado (`MaxPayloadBytes`), sem teste próprio |
| RQ-RT-07 | PASS (regra) / NOT_RUN (tela) | `live.test.ts` + mutações pegas (sinal de vida, silêncio, reconexão); a atualização na tela do painel não foi vista no navegador porque exige login do dono |

Binário real (API de desenvolvimento): pedido de teste criado e cancelado chegou como `order.created`,
`delivery.cancelled` e `order.cancelled` em menos de 1 s.

## Correções depois da revisão (2026-12-15)
- O entregador não era avisado quando a loja marcava o pedido como pronto (o registro do pedido não tem
  o entregador), e a consulta dele ficou mais lenta com o canal ativo. Migração `00011`: aviso de pedido
  também vai ao entregador da entrega. Cenário "pedido pronto chega ao entregador" e mutação pega.
- Reatribuição: o entregador que perdeu a entrega não era avisado. A auditoria da atribuição agora guarda
  o entregador anterior. Cenário A→B e mutação pega.
- O teste que derruba a escuta do banco agora só atinge o banco de testes (`datname = current_database()`);
  antes derrubava também a escuta da API de desenvolvimento (que se recuperava com `resync`).
- Conferido: a conferência periódica da sessão só lê; não renova sessão parada.
- Edição de endereço não chega ao entregador pelo canal (só pela consulta periódica).
