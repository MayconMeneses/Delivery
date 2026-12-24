# D-12: link de acompanhamento para o cliente

**Situação:** decidido em 2026-12-24. Parte 1 (situação do pedido) implementada; parte 2 (posição no mapa) ainda não.

## O que já está decidido
- D-09, decisão 1: link **por pedido**, que **expira** e mostra a posição do entregador **só durante aquela entrega**.
- D-09, decisão 4: a posição só liga em produção depois da análise com advogado (`DELIVERY_TRACKING_ENABLED`, desligada por padrão).
- A posição mostra hora e idade; falta de atualização não quer dizer que o entregador está parado (§18).

## Regras de segurança (não são opção)
- Código aleatório de 128 bits ou mais no endereço, nunca o número do pedido. O banco guarda só o resumo (hash).
- Quem tem o link vê; por isso a página **nunca** mostra telefone, endereço, sobrenome, itens, observações nem nada de outros pedidos.
- Link inválido, vencido ou cancelado responde igual (404), sem dizer qual é o caso. Limite de tentativas por endereço.
- Só leitura, sem cookie nem login; `noindex` e sem enviar o endereço da página a terceiros (o mapa não pode receber o código).
- A loja pode cancelar o link e gerar outro. Criação e cancelamento ficam na auditoria, sem gravar o código.

## Escolhas do dono
1. **Como o link chega ao cliente:** a) botão no painel que abre o WhatsApp com a mensagem pronta e botão de copiar; a loja envia (recomendado: sem custo nem provedor); b) só copiar; c) envio automático (exige provedor pago e consentimento).
2. **O que aparece:** a) situação do pedido e nome da loja (recomendado); b) também o primeiro nome do entregador; c) também o valor a pagar na entrega.
3. **Até quando vale:** a) 2 horas depois de entregue ou cancelado, e no máximo 48 horas (recomendado); b) até o fim do dia; c) 7 dias.
4. **Posição no mapa:** a) primeiro a situação, e o mapa numa segunda parte (recomendado); b) tudo junto. Nos dois casos fica desligada em produção até a análise jurídica.

## Decisão do dono (2026-12-24)
1. **a)** Botão no painel que abre o WhatsApp com a mensagem pronta, e botão de copiar. A loja envia.
2. **a)** Só o nome da loja e a situação do pedido.
3. **a)** Até 2 horas depois de entregue ou cancelado, e no máximo 48 horas depois de criado.
4. **a)** O mapa fica para a parte 2.

## Como ficou (parte 1)
- Página `/acompanhar#<código>`, separada do painel (`frontend/acompanhar.html`): não instala o app da loja no celular do cliente nem usa sessão. O código vai depois do `#`, parte que o navegador não envia; a consulta o manda no corpo de `POST /api/v1/public/order-status`. Assim ele não aparece nos registros do servidor nem do proxy.
- Código de 192 bits; a tabela `app.order_links` guarda só o hash. Gerar link **não** aceita reenvio por `Idempotency-Key`, porque a resposta guardada gravaria o código; repetir só cria outro link.
- Um pedido pode ter mais de um link valendo: o código não pode ser recuperado depois, e gerar outro não pode derrubar o que o cliente já recebeu. "Cancelar link" derruba todos os do pedido.
- **Entrega não realizada não conta como fim**, porque a loja ainda vai resolver: vale só o teto de 48 horas.
- Limite de 30 links que não abrem por endereço a cada 15 minutos, em contador separado do login. Link bom nunca é barrado.
- Gera e cancela quem pode criar pedido (proprietário, gerente, despachante e atendente).
