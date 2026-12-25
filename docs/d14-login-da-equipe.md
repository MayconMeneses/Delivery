# D-14: login da equipe

**Situação:** decidido e implementado em 2026-12-24.

## Decisão do dono
1. Quem cadastra: **dono e gerente**. O dono cuida de todos os outros perfis; o gerente, só de entregador, atendente e despachante.
2. Primeira senha: **link de uso único**, enviado pelo WhatsApp ou copiado. A própria pessoa escolhe a senha.
3. Senha esquecida: **o dono ou o gerente gera outro link**. Se quem esqueceu foi o dono, o operador troca a senha por comando no servidor.
4. Entrada: **e-mail ou celular**.

## Como funciona
- **Tela Equipe** (`/equipe`): cadastrar, mudar nome, contato e perfil, gerar link, desconectar aparelhos, desativar e reativar. Um entregador que já estava no cadastro recebe login sem duplicar.
- **Quem mexe em quem:** ninguém mexe em proprietário nem no próprio cadastro. A mesma regra vale para encerrar as sessões de outra pessoa.
- **Link** (`/acesso`): vale 24 horas e uma vez. Gerar outro cancela o anterior; mudar o contato ou desativar a pessoa também. O banco guarda só o resumo (hash) do código, que viaja depois do `#` do endereço. Link vencido, usado, cancelado ou inexistente dá a mesma resposta.
- **Senha nova pelo link** encerra todas as sessões da pessoa e não entra sozinha: ela faz o login.
- **Celular:** vale com ou sem máscara, zero e 55. Só celular brasileiro com DDD.
- **Desativar** derruba as sessões na hora e é recusado enquanto o entregador tem entrega em aberto. Reativar devolve o acesso com a mesma senha, sem reabrir as sessões antigas.
- **Trocar o perfil** também encerra as sessões.
- **Auditoria:** cadastro, mudança, link gerado e usado, desativação e reativação ficam registrados, sem o código do link.
- **Dono sem senha:** `tenant reset-owner -login <e-mail ou celular>`, com a senha em `DELIVERY_OWNER_PASSWORD`.

## Limite conhecido
O login é um só em todo o sistema. Um e-mail ou celular já usado em outra loja é recusado no cadastro, e quem trabalha em duas lojas não recebe link nem troca de contato por nenhuma delas: senão uma loja poderia tomar a conta que vale na outra. Por enquanto, a pessoa usa um contato diferente em cada loja.

Código: `backend/internal/team`, `backend/internal/auth/accesslink.go`, `backend/internal/access/login.go`, migration `00020_team_access.sql`, `frontend/src/views/TeamView.vue` e `AccessView.vue`.
