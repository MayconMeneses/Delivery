# D-15: prazo dos dados temporários

**Situação:** decidido e implementado em 2026-12-26.

## Decisão do dono
1. Registros de login: **6 meses** depois do vencimento.
2. Respostas contra repetição: **ao vencer, em 24 horas**.
3. Links vencidos: **30 dias** depois do vencimento.

## O problema
A limpeza diária (`cmd/cleanup`) já cuidava dos pontos da porta (180 dias) e do trajeto (30 dias). Estes dados ficavam guardados para sempre:

| Dado | O que tem de pessoal | Até quando o sistema precisa dele |
|---|---|---|
| Registros de login (`sessions`) | IP, navegador, data e hora, por pessoa da equipe | 12 horas (validade do login) |
| Respostas guardadas contra repetição (`idempotency_keys`) | cópia da resposta do comando, que pode ter dados do cliente | 24 horas; o celular do entregador desiste de reenviar depois de 12 |
| Links vencidos (`order_links`, `access_links`) | quem gerou e para qual pedido ou pessoa; o código fica só como resumo (hash) | 48 horas (pedido) e 24 horas (acesso) |
| Contador de tentativas de login (`login_throttle`) | IP, e e-mail só como resumo | 15 minutos |

## O que a lei pede
- Marco Civil da Internet (Lei 12.965/2014), art. 15: empresa que oferece aplicação de internet com fins econômicos guarda os registros de acesso (data, hora e IP) por **6 meses**, em sigilo. Por isso os registros de login **não devem** sair antes.
- LGPD (Lei 13.709/2018), art. 16: terminado o uso, o dado é eliminado, salvo exceções como a obrigação legal.
- A validar com advogado: se o registro de login basta como registro de acesso.

## Opções apresentadas
1. **Registros de login:** a) 6 meses depois do vencimento (recomendado: cumpre o mínimo e não guarda além); b) 12 meses, com mais histórico para investigar um acesso estranho.
2. **Respostas contra repetição:** a) ao vencer, em 24 horas (recomendado: depois disso só sobra uma cópia de dados do cliente); b) 7 dias, com mais folga para investigar um erro.
3. **Links vencidos:** a) 30 dias depois de vencer (recomendado); b) na primeira limpeza depois de vencer.

O contador de tentativas sai com 1 dia sem uso, sem pergunta: a janela dele é de 15 minutos.

## Efeito para quem usa
Nenhum. Link vencido e link apagado dão a mesma resposta, e quem está conectado continua conectado. A limpeza roda uma vez por dia, então cada item pode durar até um dia além do prazo. O que foi apagado continua nas cópias de segurança por cerca de um mês.

## Fora desta decisão
A auditoria (`audit_log`) também guarda dados de pedidos e clientes, mas é a prova de quem fez o quê. O prazo dela, dos pedidos e dos clientes depende das obrigações fiscais e da análise com advogado.

## Como funciona
Mesmo padrão das outras limpezas: a própria política do banco só deixa apagar o que venceu, mesmo que o comando erre, e a aplicação continua sem permissão de apagar. O prazo está em dois lugares, que mudam juntos: `backend/internal/retention` e a migration `00021_expired_data_retention.sql`.
