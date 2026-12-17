# M4, parte 1: PWA do entregador e fila offline (§18)

Por que primeiro: é a base técnica das outras partes do M4 e não depende de decisão do dono nem de
provedor. Financeiro, planos, assinaturas e rastreamento dependem de decisões do dono
(D-07, D-08 e D-09, dossiês abertos em 2026-12-16).

## Fatos verificados antes do desenho
- Cada passo da entrega soma exatamente 1 à versão (`deliveries.go`, `runCourierStep`). Por isso a fila
  pode prever a versão do passo seguinte (coleta v → saída v+1 → conclusão v+2).
- As chaves de idempotência guardam a resposta e hoje não expiram (`expires_at` de 24 h existe, mas
  nenhuma limpeza roda). Um reenvio atrasado com a mesma chave devolve a resposta original.
  A fila descarta comandos com mais de 12 h, dentro do prazo nominal de 24 h.

## Requisitos
| ID | Requisito | Aceite | Evidência esperada |
|---|---|---|---|
| RQ-M4-01 | PWA instalável: manifesto, ícones e service worker que guarda só o app (nunca `/api/*`) | manifesto servido; service worker ativo no build; chamadas à API não passam pelo cache | build + preview no navegador |
| RQ-M4-02 | Fila persistente dos passos do entregador (coleta, saída, conclusão, insucesso) | cada item guarda id, chave de idempotência, usuário, estabelecimento, entrega, passo, versão esperada, hora do aparelho e validade; sobrevive a recarregar a página | testes da fila |
| RQ-M4-03 | Envio em ordem por entrega; a cadeia para no primeiro recusado | sem rede: fica e tenta de novo; erro 5xx: tenta depois; 401: guarda e pede login; 409 e outros 4xx: recusado, com motivo; nada é enviado depois de um recusado da mesma entrega | testes da fila + mutação da regra de parada |
| RQ-M4-04 | Estados visíveis | "registrado no aparelho", "aguardando envio", "confirmado", "recusado"; conclusão pendente nunca aparece como confirmada | testes + tela |
| RQ-M4-05 | Fila de uma pessoa não é enviada por outra; sair com pendências exige escolha | envio só dos itens do usuário logado; logout avisa e pede confirmação explícita para descartar | testes + tela |
| RQ-M4-06 | Hora do aparelho registrada à parte | gravada na auditoria do passo; o servidor não a usa para decidir conflito | cenário no backend |
| RQ-M4-07 | Servidor seguro para comandos atrasados | reenvio atrasado não repete o efeito; entrega cancelada durante o offline → 409 sem alteração; sessão revogada → recusa | cenários no backend |
| RQ-M4-08 | Dados locais mínimos | cópia da lista de entregas para ver sem rede, com validade e apagada ao sair | testes + tela |

## Fora desta parte
- Ponto da porta (GPS) sem rede: continua exigindo conexão.
- Rastreamento contínuo, notificações push e execução em segundo plano: dependem de decisão (finalidade,
  retenção) e de comprovação no aparelho (§18).

## Como ficou (2026-12-14)
- Servidor: `device_at` opcional nos passos (coleta, saída, conclusão, insucesso), gravado só na auditoria
  (`deliveries/device.go`); hora inválida → 422. Contrato em `api/openapi.yaml` (`CourierStep`).
- Fila: `frontend/src/lib/offlineQueue.ts` (regras, sem dependência de tela), `queueStore.ts` (IndexedDB;
  sem IndexedDB, memória e aviso na tela), `courierQueue.ts` (envio ao abrir, a cada 20 s e quando a rede
  volta; cópia da lista de entregas por 12 h; apagar tudo ao sair).
- Sessão: sem rede, o app usa a última sessão guardada no aparelho (ids, perfil e permissões; nunca o
  token, que continua só no cookie HttpOnly). O servidor decide tudo quando a conexão volta.
- PWA: `public/manifest.webmanifest`, ícones gerados localmente a partir do favicon, service worker gerado
  no build (`sw/serviceWorker.ts` → `dist/sw.js`) com a lista exata de arquivos; registrado só no build.
  Sem pacotes novos.

## Resultado das verificações
| ID | Estado | Evidência |
|---|---|---|
| RQ-M4-01 | PASS | preview do build no navegador: service worker ativo, 20 arquivos no cache, manifesto com 3 ícones; com o servidor desligado a tela de login abre do cache e `/api` falha pela rede (não é servida do cache) |
| RQ-M4-02 | PASS | `offlineQueue.test.ts` (versões previstas, chave estável, validade de 12 h) |
| RQ-M4-03 | PASS | `offlineQueue.test.ts` + mutações pegas: regra de parada, filtro de usuário, ordem de envio |
| RQ-M4-04 | PASS (regra) / NOT_RUN (tela) | `effective` testado; a tela do entregador sem rede não foi vista no navegador porque exige login do entregador pelo dono |
| RQ-M4-05 | PASS (regra) / NOT_RUN (tela) | teste "nunca envia a fila de outra pessoa"; o aviso ao sair não foi visto na tela |
| RQ-M4-06 | PASS | `TestHTTPOfflineCourierSteps` (hora do aparelho na auditoria, horário do servidor no registro; mutação pega) |
| RQ-M4-07 | PASS | `TestHTTPOfflineCourierSteps` (reenvio atrasado, cancelado durante o offline → 409) e `TestRevokedSessionRejectsLateCommands` |
| RQ-M4-08 | PASS (regra) / NOT_RUN (tela) | cópia com validade em `courierQueue.ts`; apagar ao sair não foi visto na tela |

Integração com a API real (`offlineQueue.e2e.test.ts`, roda só com `DELIVERY_E2E_URL` e a senha do seed):
4/4 PASS. Cobre três passos guardados sem rede e enviados em ordem quando ela volta, o reenvio com a
mesma chave depois da entrega concluída, o pedido cancelado durante o offline (coleta e saída recusadas)
e a sessão encerrada (fila guardada e pedido de login).

Erro encontrado e corrigido no navegador: o servidor responde `Vary: Origin` e os módulos JS são pedidos
com Origin, então o cache não casava e o app ficava em branco sem rede. O service worker passou a ignorar
o Vary (arquivos com hash no nome). A versão do cache agora cobre também o código do service worker.

Correções depois da revisão (mesmo dia):
- Rede que conecta mas não responde prendia a fila e o botão. Agora o envio da fila desiste em 15 s
  (vira "sem conexão" e tenta depois) e a tela espera no máximo 4 s antes de mostrar "registrado no
  aparelho". Testes em `courierQueue.test.ts`, com as duas mutações pegas.
- Sair sem rede não encerrava a sessão no servidor (o cookie continuaria valendo). Agora o app avisa que
  é preciso conexão para sair e não apaga nada.
- O teste de integração cancela os pedidos que criou; os 5 que ficaram abertos nas primeiras execuções
  foram cancelados.

Conferido no código: só a atribuição, os passos do entregador e o cancelamento mudam a versão da entrega
(replanejar rota não muda). Uma recusa 409 na fila significa mudança real feita pela loja. Uma chave de
idempotência repetida durante o processamento espera a primeira transação e recebe a mesma resposta.

Não verificado: instalação num celular de verdade, comportamento com o app fechado e limites de
armazenamento do navegador do aparelho.
