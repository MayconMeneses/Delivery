# D-07: financeiro do estabelecimento (dossiê para decisão)

**Situação:** aberto em 2026-12-16. Nada do financeiro do M4 foi implementado; este dossiê prepara a decisão.

## Decisão do dono (2026-12-18)
1. **Pagamento do entregador:** fixo por entrega, diária + por entrega, ou não calcular, à escolha de cada estabelecimento. Parte da taxa e por distância ficam para depois do piloto. Regras com vigência: mudar a regra não muda entregas passadas.
2. **Insucesso ou cancelamento depois da saída:** o gerente decide caso a caso; o padrão é não pagar; o pagamento vira ajuste com motivo.
3. **Taxa de entrega do cliente:** continua digitada no pedido, com sugestão por tabela de bairros.
4. **Fora da primeira versão:** taxa da maquininha e do Pix, emissão fiscal, integração com maquininha ou banco e conciliação com extrato.
5. **Fechamento:** caixa do entregador + resumo do dia (já feitos nas partes 3b e 3c, ver `m4-parte3-financeiro.md`).
6. **Implementado em 2026-12-18** (parte 4 de `m4-parte3-financeiro.md`). Regra provisória, não decidida pelo dono: a diária conta o dia com ao menos uma entrega concluída. Decidido pelo dono no mesmo dia: viagem com pagamento estornado pode ser paga de novo (nunca dois pagamentos ativos).
**Depende de:** D-04 (perfil do primeiro estabelecimento: ramo, volume, número de entregadores e como eles são pagos hoje).
**Numeração:** no diagnóstico do M0 este tema era a "D-05"; o número foi reaproveitado no M3 e o tema passou a D-07 (ver `m0-diagnostico.md`).

## O que a diretriz já fixa (não depende de decisão)
- O sistema **registra e confere** dinheiro; **não guarda nem processa** dinheiro do estabelecimento (§2: "registrar pagamentos não significa processá-los"). Nada de carteira, saldo, repasse automático ou maquininha integrada sem aprovação explícita.
- Moeda BRL, em centavos inteiros (`bigint`), sem ponto flutuante (§12, H-03). Arredondamento: o valor em centavos é sempre o registrado; percentuais, se existirem, arredondam meio-centavo para cima (proposta, a confirmar junto com a opção 2).
- Movimentação confirmada não se edita: corrige-se com **ajuste ou estorno** que aponta para a original, com autor, motivo e hora (§12, invariante 6).
- Cancelar um pedido não apaga o que ele já movimentou (invariante 6).
- Separar, como registros diferentes (§12): valor comercial do pedido; situação do pagamento; recebimento (quem recebeu, quando, como); taxas; pagamento do entregador; ajustes; fechamento. A cobrança da assinatura SaaS é outro assunto (D-08).
- "Acessar financeiro" é permissão própria na matriz (§10): entregador vê só o que ele mesmo recebeu e precisa entregar.

## Como está hoje
- O pedido guarda `subtotal_cents`, `delivery_fee_cents`, `total_cents` (a soma é garantida pelo banco), `currency = 'BRL'`, `payment_method` (`cash`, `card_on_delivery`, `pix`, `prepaid`) e `payment_status` (`pending`, `paid`).
- `payment_status` só é definido **na criação** do pedido. Não há comando para marcar como pago depois, nem registro de quem recebeu, troco, estorno ou pagamento parcial.
- O entregador vê a forma e a situação do pagamento na tarefa, mas não registra o recebimento.
- Não existe cadastro de quanto o entregador ganha, nem fechamento de caixa.

## O que pode ser feito já, sem esperar a decisão
Vale para qualquer escolha abaixo, por isso pode entrar como próxima parte do M4:
1. **Recebimento na entrega:** o entregador registra "recebi R$ X em dinheiro / cartão / Pix" ao concluir (com troco, quando for dinheiro), pela fila offline, com chave de idempotência. O valor diferente do total vira divergência visível, não erro silencioso.
2. **Caixa do entregador no turno:** quanto ele recebeu em dinheiro × quanto entregou ao estabelecimento; o gerente confirma a entrega do dinheiro. Diferença fica registrada como divergência, com motivo.
3. **Ajuste e estorno** de recebimento, com motivo e permissão própria.
4. **Relatório do dia:** pedidos por forma de pagamento, recebidos, pendentes, cancelados, divergências.

## Decisões do dono (opções)
1. **Como o entregador é pago** (pode variar por estabelecimento; o sistema só calcula e mostra, não paga):
   - a) **valor fixo por entrega**: simples; comum em cidade pequena;
   - b) **diária + valor por entrega**: garante um mínimo ao entregador;
   - c) **parte da taxa de entrega** (ex.: 100% ou um percentual da taxa cobrada do cliente);
   - d) **por distância** (faixas de km): mais justo em zona rural, depende das distâncias pelas ruas (D-05) e é mais difícil de explicar;
   - e) **não calcular** (entregador fixo, com salário, fora do sistema).
   **Recomendação:** permitir (a), (b) e (e) na primeira versão, configuráveis por estabelecimento; (c) e (d) depois, se o piloto pedir. Impacto: tabela de regras de pagamento com vigência (mudar a regra não muda entregas passadas, invariante 8). Validação: fechamento de um turno real conferido à mão. Reverter: trocar a regra vale só daqui em diante.
2. **Entrega com insucesso ou cancelada depois da saída:** o entregador recebe pela viagem? (sim / não / metade / o gerente decide caso a caso). Recomendação: o gerente decide, com padrão "não paga", registrado como ajuste.
3. **Taxa de entrega do cliente:** fixa por estabelecimento, por bairro, ou por distância? Hoje é digitada no pedido. Recomendação: manter digitada + tabela por bairro como sugestão (Croatá tem poucos bairros e muita zona rural, onde a tabela por bairro não basta).
4. **Taxa da maquininha e do Pix do estabelecimento:** registrar (para o relatório de lucro) ou ignorar? Recomendação: ignorar na primeira versão; registrar exige saber o contrato de cada um.
5. **Fechamento:** por turno do entregador, por dia, ou ambos? Recomendação: turno do entregador (caixa) + resumo do dia.
6. **Fora do escopo, confirmar:** emissão fiscal, integração com maquininha/banco, conciliação com extrato bancário. Recomendação: fora da primeira versão (§2).

## Riscos
- Entregador com dinheiro no bolso e sem rede: o recebimento entra na fila offline; o caixa só fecha quando tudo sincronizar (mostrar "pendente de envio").
- Regra de pagamento mal configurada paga errado o turno inteiro: mostrar a prévia do fechamento antes de confirmar.

## Não verificado (NOT_RUN)
- Como os estabelecimentos de Croatá pagam entregadores hoje (depende da D-04).
