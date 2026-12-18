# D-08: planos, assinaturas e cobrança do SaaS (dossiê para decisão)

**Situação:** aberto em 2026-12-16. Nada implementado. Nenhuma conta foi criada em provedor de cobrança.

## Decisão do dono (2026-12-18)
1. **Um plano só no piloto**, medindo pedidos por mês e entregadores ativos; faixas depois, com dados. Preço definido pelo dono, guardado com vigência.
2. **Inadimplência:** depois da carência, bloqueia só **criar pedido novo**; o que está em andamento termina, consulta e exportação continuam; volta assim que o pagamento é registrado, sem perder dados.
3. **Teste grátis de 30 dias; carência de 7 dias** com aviso no painel.
4. **Cobrança manual fora do sistema** no piloto: o sistema registra "pago até DD/MM" com autor e comprovante. Nenhuma conta em provedor.
5. **Limite estourado no mês:** não se aplica enquanto houver um plano só (sem limites); decidir junto com as faixas.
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
