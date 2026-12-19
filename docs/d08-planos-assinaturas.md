# D-08: planos, assinaturas e cobrança do SaaS (dossiê para decisão)

**Situação:** aberto em 2026-12-16. Nada implementado. Nenhuma conta foi criada em provedor de cobrança.

## Decisão do dono (2026-12-18)
1. **Um plano só no piloto**, medindo pedidos por mês e entregadores ativos; faixas depois, com dados. Preço definido pelo dono, guardado com vigência.
2. **Inadimplência:** depois da carência, bloqueia só **criar pedido novo**; o que está em andamento termina, consulta e exportação continuam; volta assim que o pagamento é registrado, sem perder dados.
3. **Teste grátis de 30 dias; carência de 7 dias** com aviso no painel.
4. **Cobrança manual fora do sistema** no piloto: o sistema registra "pago até DD/MM" com autor e comprovante. Nenhuma conta em provedor.
5. **Limite estourado no mês:** não se aplica enquanto houver um plano só (sem limites); decidir junto com as faixas.
## Implementado (2026-12-19)
- **Quem grava:** só o operador da plataforma, pelo comando `cmd/billing` (papel `delivery_migrator`, como o `purge-observations`). A aplicação só lê: não há rota que grave assinatura, e o banco recusa a gravação pelo papel da aplicação (testado). Uma tela para o operador exigiria um "administrador da plataforma" que o sistema ainda não tem; fica para quando o dono quiser.
- **Teste grátis:** 30 dias contados pelo servidor no fuso do estabelecimento (quem cria não escolhe o prazo). Estabelecimentos que já existiam ganharam 30 dias a partir da migração, não da criação.
- **"Pago até":** livro só de inclusão (`subscription_payments`) com data, valor opcional, referência do comprovante e autor. Vale o registro mais recente, então uma data digitada errada se corrige registrando de novo (o erro fica na história).
- **Datas:** "pago até 10/01" vale o dia 10 inteiro no fuso da loja; carência de 11 a 17; pedido novo bloqueado a partir do dia 18. Mesma regra depois do teste grátis.
- **Bloqueio:** gatilho no banco na criação de pedido (HTTP 402, código `subscription_blocked`). Andamento, entrega, recebimento, prestação de contas, consultas e financeiro continuam (testado com o estabelecimento bloqueado). Repetir um pedido já aceito antes do bloqueio devolve a resposta original. Pagamento registrado libera na hora.
- **Preço:** tabela com vigência imposta pelo servidor; gravada só pelo operador. Enquanto o dono não definir, o painel recebe `price_cents` nulo.
- **Painel:** aviso nos últimos 7 dias do teste, na carência (com o dia em que bloqueia) e quando bloqueado. O entregador não vê.
- **Uso medido** (relatório `cmd/billing status`): pedidos criados no mês e entregadores ativos no mês, no fuso da loja. Calculado na hora, nada guardado.

### Provisório (não decidido pelo dono)
- "Entregador ativo" = ao menos uma entrega concluída no mês.
- Comprovante é uma referência em texto (ex.: id do Pix), não arquivo anexado.
- Aviso no painel só nos últimos 7 dias do teste grátis; nenhum aviso antes do vencimento de uma assinatura paga.

### Verificado
- `TestHTTPSubscription` (6 cenários): teste de 30 dias; estabelecimento não grava pagamento, preço nem prazo, e não escolhe o prazo ao ser criado; último dia da carência ainda cria pedido e o dia seguinte bloqueia só pedido novo (com o andamento completo até a prestação de contas); repetição idempotente devolve o 201 original; pagamento libera na hora, correção por novo registro, "pago até hoje" vale hoje; fuso (Kiritimati bloqueado e Pago Pago em carência no mesmo instante); relatório do operador, lista sem filtro, preço, isolamento entre estabelecimentos e o operador sem a marca não lista nem grava. Teste da leitura de valores em reais do comando.
- Mutações pegas (teste de controle antes e depois, exigindo a linha do teste): dia em UTC; carência de 6 dias; maior data em vez do último registro; bloqueio também em pedido em andamento; aplicação com permissão de gravar pagamento; gatilho do teste grátis desligado; operador listando sem a marca; preço gravado sem a marca; rota de assinatura aberta ao entregador; lista sem filtro vazia (defeito real achado ao rodar o comando no banco de desenvolvimento, corrigido); no app, dia do bloqueio errado no aviso e aviso do teste com um dia a menos.
- Suítes: backend com gofmt e vet limpos e todos os pacotes ok; app 114/114 com os testes contra a API real; build ok.
- Banco de desenvolvimento: migração aplicada; `cmd/billing status` mostra a demonstração em teste grátis até 2027-01-18.
- Navegador (API simulada): aviso de carência "bloqueados a partir de 19/12" e aviso de bloqueado; 375 px sem rolagem lateral.

### Não verificado (NOT_RUN)
- Telas com login real; mensagem do formulário de pedido ao receber o 402 vista só no código (o formulário mostra o texto do servidor).
- O ajuste da migração que preenche o teste dos estabelecimentos antigos foi conferido no banco de desenvolvimento, não num teste automático.

**Numeração:** no diagnóstico do M0 este tema era a "D-06"; o número foi reaproveitado no M3 e o tema passou a D-08.

## O que a diretriz já fixa (não depende de decisão)
- Plano tem recursos habilitados, limites, medição de consumo e histórico (§12).
- É preciso definir ativação, troca de plano, carência, inadimplência, suspensão, reativação e **o que acontece com entregas em andamento** quando a assinatura vence ou o limite estoura (§12).
- Limites são checados no backend, inclusive com pedidos simultâneos (§12). Ex.: dois cadastros de entregador ao mesmo tempo não podem passar do limite.
- Integração de cobrança valida a origem dos avisos (webhooks), aceita aviso repetido, atrasado e fora de ordem, e concilia com o provedor (§12).
- **A cobrança não comanda a operação sem política explícita** (§12): um aviso de "pagamento atrasado" não suspende ninguém sozinho; quem suspende é a regra aprovada abaixo, com auditoria.
- Contratar provedor, abrir conta e aceitar termos é decisão e ato do dono (§4). Nada disso foi feito.

## Como está hoje
- Não existe plano, assinatura, limite ou cobrança. Cada estabelecimento (tenant) é criado pela administração e usa tudo.

## Decisões do dono (opções)
1. **O que diferencia os planos** (limites medidos pelo sistema):
   - entregadores ativos;
   - pedidos por mês;
   - usuários do painel;
   - roteirização automática (motor) ligada ou não;
   - rastreamento (D-09) ligado ou não.
   **Recomendação:** começar com **um plano só** no piloto e medir o consumo real; criar faixas depois, com dados. Pedidos por mês e entregadores ativos são os limites mais fáceis de explicar.
2. **Preço:** decisão comercial do dono. O sistema guarda o preço em centavos com vigência (mudar o preço não muda o que já foi cobrado).
3. **Teste grátis e carência:**
   - teste: 14 ou 30 dias;
   - carência depois do vencimento: recomendação **7 dias** com aviso no painel, antes de qualquer restrição.
4. **Inadimplência e suspensão (o ponto mais sensível):**
   - a) **recomendado:** depois da carência, bloqueia **criar pedido novo**; tudo o que já está em andamento (pedidos, entregas na rua, fila offline do entregador) termina normalmente; consulta e exportação continuam liberadas;
   - b) bloquear tudo (inclusive entregas em andamento): **não recomendado**, deixa cliente final sem pedido e entregador sem conseguir concluir;
   - c) só avisar, nunca bloquear.
   Reativação: assim que o pagamento é confirmado, sem perder dados. Dados de quem cancelou: guardar por um prazo (proposta: 90 dias) e depois exportar e apagar, conforme política de retenção (§20).
5. **Limite atingido no meio do mês:** recomendação: avisar em 80% e 100%; ao passar de 100%, **não barrar pedido** (perder venda do estabelecimento é pior) e cobrar o excedente ou sugerir troca de plano. Alternativa: barrar ao chegar no limite.
6. **Como cobrar:**
   - a) **recomendado para o piloto:** cobrança manual fora do sistema (Pix ou boleto do dono); o sistema só registra "pago até DD/MM" com autor e comprovante. Custo zero de provedor, nenhuma conta nova, e a regra de suspensão já funciona;
   - b) provedor de cobrança recorrente integrado, quando houver vários clientes. Comparação abaixo.

## Provedores de cobrança (preços oficiais lidos em 2026-12-16)
Preço padrão para receber; promoções marcadas. Conferir na conta antes de contratar: os próprios sites dizem que o contrato pode ter outras condições.

| Provedor | Pix | Boleto | Cartão de crédito à vista | Assinatura |
|---|---|---|---|---|
| **Asaas** | R$ 1,59 por recebido (promoção para conta nova: R$ 0,79 por 3 meses) | R$ 1,59 (promoção: R$ 0,79 por 3 meses) | R$ 0,49 + 2,99% (promoção: + 1,99% por 3 meses) | recorrência incluída, sem taxa extra visível; percentual de cartão vale "por cobranças recebidas para assinaturas" |
| **Stripe** | 1,19% por Pix pago | R$ 3,45 por boleto | 3,99% + R$ 0,39 (cartões nacionais) | Billing: **+ 0,7%** do volume de assinaturas |
| **Mercado Pago** | não conferido | não conferido | não conferido | não conferido |

- Mercado Pago: as páginas de tarifas recusaram acesso automatizado (HTTP 403). Os números de blog encontrados se contradizem; não usar sem conferir na conta.
- Exemplo só para comparar (mensalidade de R$ 100 paga por Pix): Asaas R$ 1,59; Stripe R$ 1,19 + R$ 0,70 = R$ 1,89.
- **Recomendação, quando chegar a hora:** Asaas, por ser brasileiro, ter Pix e boleto com valor fixo baixo, recorrência inclusa e avisos (webhooks) documentados. Decidir só quando houver clientes pagantes; até lá, opção 6a.

## Riscos
- Aviso do provedor repetido ou fora de ordem reativando quem cancelou: guardar o identificador do evento, aplicar só a transição válida a partir do estado atual, conciliar diariamente com a consulta ao provedor.
- Suspensão por erro do provedor: a suspensão é sempre uma transição do nosso lado, com carência e aviso, e o dono pode desfazer na hora.

## Fontes
- https://www.asaas.com/precos-e-taxas (lido no navegador em 2026-12-16)
- https://stripe.com/br/pricing (lido no navegador em 2026-12-16)
- https://www.mercadopago.com.br/custos-receber-pagamentos (HTTP 403 em 2026-12-16)

## Não verificado (NOT_RUN)
- Tarifas do Mercado Pago.
- Taxas dentro de uma conta real (só o preço público foi lido).
