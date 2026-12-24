# D-12: link de acompanhamento para o cliente

**Situação:** decidido em 2026-12-24. Partes 1 (situação do pedido) e 2 (posição no mapa) implementadas. A posição segue desligada por padrão: em produção, só depois da análise com advogado.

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
- "Cancelar links enviados" aparece mesmo depois de recarregar o painel ou em outro computador.

## Como ficou (parte 2: posição no mapa)
- Só com `DELIVERY_TRACKING_ENABLED` ligado e o pedido a caminho. Desligado, a página não fala em mapa.
- **Um cliente não pode descobrir onde o outro mora.** O servidor só manda a posição quando todas valem:
  - foi recebida depois da saída para esta entrega;
  - esta é a única entrega a caminho do entregador (se ele marcar saída de várias juntas, ninguém vê o mapa até sobrar uma);
  - o ponto está a mais de 200 m (mais a margem do GPS) do endereço das outras paradas dele: as que ainda leva e as concluídas nas últimas 2 horas;
  - se outra parada não tem localização **confirmada** (sem ponto ou só aproximada, que pode estar longe da porta), ela já foi concluída há mais de 5 minutos.
- Fora disso a página diz que o mapa aparece quando o entregador estiver a caminho só daquela entrega, sem explicar o motivo.
- Vai só latitude, longitude (4 casas, ~11 m), precisão e idade. Sem nome do entregador, sem trajeto e sem marcar o endereço do cliente.
- Posição com mais de 2 minutos aparece esmaecida e com aviso. Entregue, a posição some na hora.
- O aviso na tela do entregador agora diz que o cliente com o link também o vê.
- O mapa de fundo vem da Geoapify: o aparelho do cliente pede as imagens a ela (que recebe o IP e a região vista). O código do link não vai junto. **Para a análise com advogado.** O domínio de produção precisa estar autorizado na chave do mapa; origem não autorizada recebe 401 e o fundo fica cinza (confirmado nos testes).

## Conferência da página do cliente (20 itens de site, 2026-12-24)
| Item | Estado |
|---|---|
| 1. Política de privacidade | **falta**: depende do texto do dono (com o advogado) |
| 2. Termos de uso | **falta**: idem |
| 3. Ação principal clara | OK: uma por tela ("Atualizar agora" ou "Tentar de novo") |
| 4. Perguntas frequentes | não se aplica: página de situação, não de venda |
| 5. robots.txt | OK: bloqueia tudo de propósito |
| 6. sitemap.xml | não se aplica: página privada, `noindex` |
| 7. 404 próprio | OK: endereço inexistente responde 404 com página própria (`frontend/404.html`), conferido no proxy de produção; o link inválido tem tela própria e a API responde 404 |
| 8. Texto alternativo | não se aplica: sem imagens (os pontos das etapas são decorativos) |
| 9. Medição de visitas | não se aplica: nenhuma instalada |
| 10. Título | OK: próprio da página |
| 11. Descrição | OK: própria da página |
| 12. Compartilhamento | parcial: título e descrição sem dado do pedido; sem imagem; prévia real no WhatsApp **não verificada** |
| 13. Ícone | parcial: SVG da aba; sem ícone de atalho, de propósito (não é app para o cliente) |
| 14. Endereço canônico | não se aplica: `noindex` |
| 15. Cookies | não se aplica: a página não usa cookie |
| 16. Celular | parcial: 320 e 360 px emulados, sem rolagem lateral em 320; aparelho real e telas largas **não verificados** |
| 17. Acessibilidade | parcial: contraste dos textos calculado (mínimo 5,1:1), etapas e avisos marcados para leitor de tela; Lighthouse e leitor de tela **não verificados** |
| 18. Formulários | não se aplica: não há |
| 19. Links quebrados | só os créditos do mapa, exigidos pelo provedor; destino **não verificado** |
| 20. Desempenho | parcial: cerca de 35 kB comprimidos; com o mapa na tela, mais ~51 kB e as imagens; Core Web Vitals **não medidos** |
