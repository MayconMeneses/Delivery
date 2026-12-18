# M4, parte 3: financeiro que não depende da D-07 (§12)

Por que agora: o dossiê D-07 (`d07-financeiro.md`) separou o que vale para qualquer modelo de
pagamento do entregador. Estas partes servem a todas as opções e podem ser feitas antes da decisão.
Pedido do dono em 2026-12-17.

O sistema **registra e confere** dinheiro; não guarda nem processa (§2).

## Parte 3a: recebimento na entrega, pela loja e estorno

### Regras
| ID | Regra | Onde |
|---|---|---|
| RQ-FIN-01 | Lançamento confirmado não muda nem some: a aplicação só tem SELECT e INSERT. Corrige-se com estorno, que aponta para o original. | `00012_payment_entries.sql` |
| RQ-FIN-02 | "Recebido" do pedido = soma dos lançamentos. `payment_status` do pedido segue sendo o declarado na criação; as duas coisas ficam separadas (§12). | `finance.ReceivedCents` |
| RQ-FIN-03 | O entregador informa forma, valor e, em dinheiro, quanto o cliente deu (troco), **no mesmo comando** do "Entreguei". Vale a mesma chave de idempotência e a mesma fila offline. | `POST /deliveries/{id}/complete` |
| RQ-FIN-04 | Valor diferente do total, ou pagamento de pedido já pago, **não é recusado**: é fato, vira divergência visível (relatório, parte 3c). | `finance` |
| RQ-FIN-05 | Dado mal formado (valor zero, negativo ou acima de R$ 100.000; cliente deu menos que o valor; troco em cartão ou Pix; forma desconhecida) recusa a conclusão inteira com 422. O app confere **as mesmas regras antes** de pôr na fila, com os mesmos casos (`backend/api/payment-validation-cases.json`). | `Payment.Validate`, `validatePayment` |
| RQ-FIN-06 | Só a conclusão aceita recebimento. Coleta ou saída com `payment` dão 422. | `completeStep` |
| RQ-FIN-07 | Entrega e entregador do lançamento vêm da entrega concluída no servidor, nunca do corpo da requisição. | `completeDelivery` |
| RQ-FIN-08 | Concluir sem recebimento continua aceito: aparelhos com a versão antiga na fila, pedidos já pagos, ou "Entreguei sem receber". | `completeStep` |
| RQ-FIN-09 | A loja (dono ou gerente, `finance.manage`) registra recebimento no pedido. Dinheiro de pedido **já entregue** fica no caixa do entregador da entrega; Pix ou cartão, e dinheiro antes da entrega, não. | `RecordByStaff` |
| RQ-FIN-10 | Estorno: motivo obrigatório; valor negativo igual ao original; mesma forma e entregador; um por lançamento (índice único no banco); estorno não se estorna (registra-se um recebimento novo). | `Reverse` |
| RQ-FIN-11 | Ler o financeiro do pedido: `finance.read` (dono, gerente, auditor). Entregador e despachante não leem. | rotas |
| RQ-FIN-12 | O entregador vê quanto falta cobrar: o total menos o que a loja já registrou ("a loja já registrou R$ X"). | `received_cents` na tarefa |
| RQ-FIN-13 | Conclusão recusada que levava recebimento: o aviso mostra o valor e pede para avisar a loja (o dinheiro está com ele). | `CourierView` |
| RQ-FIN-14 | Isolamento: outro estabelecimento não lê, não lança e não estorna (404). | RLS, FKs compostas |

### Decisões técnicas
- **Recebido calculado na leitura, sem coluna nova no pedido.** Guardar uma cópia exigiria lembrar de atualizá-la em todo caminho, na ordem certa de travas; somar os lançamentos é sempre a verdade.
- **Pedido próprio para a conclusão** (`completeStep`), em vez de pôr `payment` no passo comum: assim coleta e saída não aceitam recebimento por engano.
- **Travas:** recebimento pela loja e estorno travam a linha do pedido (mesma ordem do backend: pedido antes da entrega). Estorno relê o original depois da trava; o índice único em `reverses_id` garante o mesmo no banco.
- **Tempo real:** `payment` e `cash_handover` entram na lista de avisos; o registro de auditoria leva `courier_id`, então o entregador do dinheiro também é avisado.
- **Permissão nova** `finance.manage`: dono e gerente.

### Verificado
- Go: `TestHTTPPayments` (11 casos pela API HTTP, respostas conferidas pelo contrato OpenAPI) e `TestValidateSharedCases`; `permissions_test` com `finance.manage`.
- App: `payment.test.ts` (mesmos 13 casos do servidor e regra de cobrança) e `courierQueue.payment.test.ts` (a conclusão leva o recebimento, a coleta nunca).
- Suítes completas: backend todo PASS (gofmt e vet limpos); app 100/100, com os 4 testes contra a API real.
- Mutações (defeito colocado de propósito, teste tem de falhar), todas pegas:
  - backend: recebimento aceito na coleta; troco menor que o valor aceito; Pix da loja no caixa do entregador; entregador fora do lançamento; estorno com valor positivo; estorno de estorno; recebido zerado na tarefa; índice único de estorno removido do banco de testes;
  - app: troco menor aceito; conclusão sem o recebimento; recebimento guardado na coleta (pego depois de um teste novo: o envio já o descartava, então a primeira versão do teste não via); "a loja já registrou" ignorado.
- Estorno com valor positivo e estorno de estorno também são barrados pelas regras do banco, além do código.
- Navegador, **com a API simulada dentro da página** (sem login real; ver abaixo):
  - os dois cartões aparecem certos: "Cobrar R$ 45,90 · Dinheiro" e "Cobrar R$ 35,90 · Pix (a loja já registrou R$ 10,00)";
  - cliente deu R$ 40,00 para R$ 45,90: recusado na tela e nada enviado;
  - cliente deu R$ 50,00: troco R$ 4,10; corpo enviado com `payment` `{cash, 4590, 5000}` e `expected_version` 4;
  - em 375 px: sem rolagem lateral, Pix já marcado com R$ 35,90 e sem campo de troco.

### Não verificado (NOT_RUN)
- Tela com login real de entregador: a leitura da senha de teste gerada para isso foi bloqueada. O caminho real (servidor e banco) está coberto pelos testes de cenário.
- Celular real.

## Parte 3b: caixa do entregador (2026-12-17)
- Tabela `cash_handovers` (só inclusão): o gerente (`finance.manage`) registra o dinheiro que o entregador entregou à loja. Guarda o retrato do saldo (`expected_cents`); valor diferente exige observação (no código e no banco).
- Saldo nunca é guardado: dinheiro com o entregador = recebimentos em dinheiro dele (com estornos) − entregas à loja. Pix e cartão não entram.
- Rotas: `GET /finance/cash` e `GET /couriers/{id}/cash` (`finance.read`), `POST /couriers/{id}/cash-handovers` (`finance.manage`), `GET /courier/cash` (o próprio entregador, pelo usuário logado).
- O entregador vê na tela "Dinheiro com você: R$ X".
- Registrar trava a linha do entregador, para dois gerentes não registrarem o mesmo dinheiro com o mesmo saldo.

### Verificado
- `TestHTTPCashHandover` (cada um vê só o próprio dinheiro, Pix fora, estorno sai do caixa, diferença com observação, dois gerentes ao mesmo tempo, permissões, outro estabelecimento, sem UPDATE). App: checagem de tipos ok.
- Mutações pegas: caixa sem filtro de entregador; Pix contado no caixa; caixa do entregador lido sem o usuário logado.
- Não pega pelo teste, por ter segunda proteção: tirar a exigência de observação no código (o banco recusa).
- Mutação "sem trava do entregador": refeita na parte 3c (resultado lá).
- Migration 00013 aplicada no banco de desenvolvimento junto com a parte 3c.

## Parte 3c: fechamento do dia e telas do painel (2026-12-18)
- `GET /api/v1/finance/daily?date=AAAA-MM-DD` (`finance.read`; sem data = hoje). O dia é o do fuso do estabelecimento (`tenants.timezone`) e conta pela hora em que o servidor gravou (`recorded_at`), nunca a do aparelho, que pode estar errada ou ter ficado sem rede.
- Totais: por forma (dinheiro, cartão, Pix, já com estornos), recebimentos, estornos, líquido e dinheiro entregue pelos entregadores no dia.
- Para conferir (um tipo por pedido, nesta prioridade): cancelado com recebimento; insucesso com recebimento; recebido em pedido já pago; entregue sem recebimento; valor recebido diferente do total (só entregues: Pix parcial de pedido em aberto não conta). Entram os pedidos com entrega encerrada, cancelamento ou lançamento no dia; o recebido é a soma de todos os lançamentos do pedido.
- Painel: nova tela **Financeiro** (`/financeiro`, dono, gerente e auditor; link no topo) com o fechamento do dia, a lista para conferir (com os pagamentos de cada pedido) e o dinheiro com cada entregador (registrar entrega de dinheiro; observação obrigatória se o valor for diferente). No cartão do pedido, botão **Pagamentos**: lançamentos, recebimento pela loja e estorno com motivo. Quem não tem `finance.manage` (auditor) só vê.

### Verificado
- `TestHTTPDailyReport`: totais por forma; as cinco divergências e os dois casos que não podem aparecer (pago certo; Pix parcial em aberto); lançamento gravado às 23:30 de São Paulo (02:30 UTC do dia seguinte), com o aparelho dizendo outro dia, cai no dia certo; dinheiro entregue no dia; data inválida 422; despachante 403; auditor 200; outro estabelecimento não vê nada.
- App: `finance.test.ts` (observação na entrega de dinheiro, motivo do estorno, rótulos, data); tipos ok.
- Suítes completas: backend todo PASS (gofmt e vet limpos); app 106/106, com os testes contra a API real; build ok.
- Mutações pegas: dia pela hora do aparelho; dia em UTC em vez do fuso da loja; "entregue sem recebimento" removido; Pix parcial de pedido em aberto contado como divergência; "cancelado com recebimento" removido; no app, entrega de dinheiro diferente sem observação e estorno sem motivo.
- **Trava do entregador (parte 3b):** tirar o `FOR UPDATE` **não** era pego pelo teste dos dois gerentes ao mesmo tempo (3 de 3 passaram), porque os dois pedidos HTTP não chegam a colidir. Novo teste `TestCashHandoverLocksCourier` segura a primeira transação aberta e exige que a segunda espere e depois veja o saldo zerado: sem a trava falha 3 de 3; com ela passa 3 de 3. O teste antigo ficou, mas não prova a trava.
- Uma rodada de mutações foi descartada: o computador reiniciou no meio, o banco ficou fora e todos os "pegou" vieram da falta de banco. Refeitas com o banco de pé, exigindo a linha do teste que falhou.
- Navegador, com a API **simulada na página** (a senha de teste não é lida pelo assistente): tela no computador e em 375 px sem rolagem lateral; entrega de dinheiro diferente sem observação é barrada sem enviar nada e, com observação, envia `{amount_cents: 8000, note}`; estorno sem motivo barrado, com motivo envia `{reason}`; lançamento estornado aparece riscado e sem botão.

### Não verificado (NOT_RUN)
- Telas com login de gerente e auditor (o dono conferiu a tela Financeiro com login real em 2026-12-18: tudo certo).
- Visão do auditor sem botões de ação (o código esconde pelo `finance.manage`; não conferido na tela).
