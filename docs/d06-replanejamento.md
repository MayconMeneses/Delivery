# D-06: replanejar com entregadores já na rua (política de congelamento)

**Situação:** política **provisória** em uso desde 2026-12-14, a mais conservadora possível. O que vai além dela é decisão do dono (opções no fim).

## O que a diretriz já fixa (não depende de decisão)
- Entrega coletada não muda de entregador sozinha; transferir exige fluxo próprio (invariante 5).
- Concluídas, insucessos e o histórico não mudam (invariante 4).
- Paradas em execução e pedidos coletados são preservados (§16).
- Na primeira versão, replanejar é só manual; reotimização automática fica para depois (§8).
- O Go confere tudo de novo antes de aplicar; a proposta inteira é recusada se a operação mudou (§16).

## Política provisória (em uso)
| Situação da entrega | No replanejamento |
|---|---|
| A caminho (o entregador saiu para ela) | **Congelada**: fica à frente da rota, fora do cálculo |
| Coletada, ainda não a caminho | Fica com o mesmo entregador; **a ordem pode mudar** |
| Atribuída a quem está na rua, ainda não coletada | Fora do cálculo ("o entregador está na rua; entra na rota quando ele voltar para coletar") |
| Atribuída a quem está no estabelecimento | Fica com o mesmo entregador (como antes) |
| Pronta e sem entregador | Vai para quem **não** está na rua |

- **Ponto de partida de quem está na rua** (não há GPS; rastreamento é do M4), sempre marcado como estimado na tela:
  - se há entrega a caminho, o endereço dela;
  - senão, a última entrega concluída depois da coleta atual;
  - senão, o estabelecimento.
- Quem está na rua não paga a penalidade de "acionar mais um entregador".
- **Aplicação:** a proposta é recusada (409) se o entregador deu qualquer passo depois do cálculo (saiu, coletou ou concluiu), inclusive nas entregas congeladas. Aplicar não muda o estado de nenhuma entrega que ele leva: só grava a nova ordem, com as congeladas na frente.
- **Contrato** com o motor: `routing.v2`. O ponto de partida vai como índice da matriz, nunca como coordenada.

## Decisões do dono (opções)
1. **Passar entrega atribuída e não coletada para outro entregador** quando quem a tinha está na rua. Hoje ela espera ele voltar. A favor: atende antes. Contra: desfaz um compromisso já comunicado ao entregador.
2. **Dar pedido novo a quem está na rua**, com volta ao estabelecimento para coletar. Hoje não acontece. Exige modelar o trecho de volta e a coleta no meio da rota: é a mudança maior.
3. **Limite de ganho mínimo**: só propor nova ordem se ela economizar, por exemplo, 5 minutos ou mais, para não mudar a rota do entregador à toa.
4. **Aviso e confirmação do entregador** quando a rota dele muda. A diretriz pede isso (§16). Ainda não existe: a tela do entregador só mostra a ordem nova.

## Verificado
- Motor Python: 17 testes (inclui partir do nó do entregador, com a melhor ordem possível, e entradas inválidas).
- Backend: cenários com banco real:
  - entrega a caminho congelada à frente;
  - pedido novo fora da rota de quem está na rua;
  - recusa quando ele sai, coleta ou conclui no meio do caminho;
  - partida pela última entrega concluída;
  - pela API HTTP, resposta conferida pelo contrato OpenAPI.
- A conferência de versão na aplicação passou por teste de mutação: removida, o teste falha.
- **Defeito achado e corrigido:** o OR-Tools chegou a dar pedido novo a quem estava na rua (só o limite de paradas impedia). Agora a regra é explícita nos dois motores e na validação.

## Não verificado (NOT_RUN)
- Na tela, com o dono logado.
- Com entregadores reais na rua.
- Aviso ao entregador (opção 4).
