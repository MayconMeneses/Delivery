# M0 — Diagnóstico e enquadramento

**Data:** 2026-12-06
**Diretriz:** `prompt_mestre_delivery_v3.md` (v3.0), na pasta-mãe `Área de Trabalho`
**Situação do marco:** diagnóstico concluído. Nenhuma decisão bloqueia o M1.

---

## 1. Estado observado (fatos)

| Item | Observado | Como foi verificado |
|---|---|---|
| Pasta do projeto | `C:\Users\maico\OneDrive\Área de Trabalho\Delivery` estava **vazia**: sem código, sem Git, sem documentação | `Get-ChildItem -Force -Recurse` |
| Go | 1.27.0 windows/amd64 | `go version` |
| Node / npm | v24.20.0 / 11.19.0 | `node --version`, `npm --version` |
| Python (host) | 3.14.7 | `python --version` |
| Git | 2.55.0 | `git --version` |
| Docker | cliente 29.9.3 e Compose v5.7.0. O **daemon não estava rodando** e o Docker Desktop foi iniciado nesta sessão | `docker version` falhou ao conectar no pipe |
| PostgreSQL / Redis no host | não instalados. Vão rodar em containers, então não é problema | `Get-Command psql`, `redis-server` |

**O que não foi verificado:** se o daemon Docker terminou de subir, recursos de máquina (RAM/CPU para Postgres + Go + Python), acesso a provedores de mapas, contas de nuvem, orçamento e domínio.

## 2. Classificação das informações (seção 3 da diretriz)

### Decisões aprovadas (vêm da diretriz)
- Stack da seção 7: Go em monólito modular, Vue 3 + TS, Python + OR-Tools, PostgreSQL + PostGIS, WebSocket, OpenAPI 3.1 e Docker. Redis e RabbitMQ entram somente quando forem justificados.
- Escopo: gestão operacional B2B. **Fora do escopo:** marketplace, cardápio público, checkout de consumidor, estoque, emissão fiscal e custódia de dinheiro.
- Go é a autoridade sobre estados e autorização. Python apenas propõe.
- Isolamento por `tenant_id` + RLS + autorização no backend.
- Roadmap M0 a M7. M1 é piloto e não equivale ao Horizonte 1.

### Hipóteses provisórias (reversíveis)

| ID | Hipótese | Justificativa | Impacto se errada | Como validar | Depende dela |
|---|---|---|---|---|---|
| H-01 | Relação **1 tenant = 1 estabelecimento** no piloto | Seção 9 manda não presumir multiunidade | Migration para separar organização e unidade | Perguntar ao dono antes do M4 | Modelo de dados do M1 |
| H-02 | Pedidos entram **por digitação no painel** (atendente) | Nenhum canal de origem foi aprovado | Teria que criar API de entrada ou integração | Confirmar com o dono / primeiro cliente piloto | Tela de pedidos do M1 |
| H-03 | Moeda **BRL**, guardada em **centavos inteiros** (`bigint`) | Seção 12 proíbe ponto flutuante | Baixo: conversão simples | Revisão do financeiro no M4 | Tabela de pedidos |
| H-04 | Fuso padrão `America/Sao_Paulo`, configurável por estabelecimento | Produto brasileiro | Baixo | Configuração do tenant | Jornadas e janelas |
| H-05 | No M1 o endereço é confirmado **manualmente** (texto + marcador no mapa ou coordenadas digitadas), sem provedor externo | Provedor de mapas ainda não aprovado | Nenhum: o M2 substitui | Já previsto pela seção 13 (marcador manual) | Fluxo de endereço do M1 |
| H-06 | Volume do piloto: até ~200 pedidos/dia e ~20 entregadores por tenant | Não informado. É ordem de grandeza de restaurante médio | Dimensionamento do solver (M3) | Dados do piloto | Metas de desempenho (propostas) |
| H-07 | Autenticação com senha local (Argon2id) + sessão em cookie `HttpOnly` para o painel; token de sessão revogável para a PWA | Seção 20 | Médio | Revisão de segurança no M1 | Módulo de acesso |

### Decisões pendentes

| ID | Decisão | Bloqueia | Recomendação |
|---|---|---|---|
| D-01 | Local do repositório | — | **Resolvida pelo dono:** o projeto fica na pasta atual (o OneDrive está desativado, só restou o nome) |
| D-02 | Região inicial (cidade/estado) | M2 (LAI) | **Resolvida pelo dono em 2026-12-07:** Croatá, Ceará (IBGE 2304236, microrregião da Ibiapaba) |
| D-03 | Provedor de mapas/geocodificação (Google, fornecedor OSM, instância própria) | M2 | **Resolvida em 2026-12-07: Geoapify** (ver `docs/d03-provedor-mapas.md`) |
| D-04 | Perfil do primeiro estabelecimento (ramo, volume real, número de entregadores) | Metas e M3 | Informar quando houver cliente piloto |
| ~~D-05~~ | Modelo financeiro | M4 | **Renumerada para D-07** em 2026-12-16 (o número D-05 foi usado no M3 para distâncias pelas ruas) |
| ~~D-06~~ | Planos e preços do SaaS | M4 | **Renumerada para D-08** em 2026-12-16 (o número D-06 foi usado no M3 para replanejamento) |
| D-05 | Distâncias e tempos pelas ruas (M3) | M3 | **Resolvida pelo dono:** OSRM próprio (`docs/d05-distancias-por-rua.md`) |
| D-06 | Replanejar com entregadores na rua (M3) | — | Política provisória em uso; opções em aberto (`docs/d06-replanejamento.md`) |
| D-07 | Financeiro do estabelecimento (pagamento do entregador, recebimento, caixa, ajustes) | M4 | **Decidida em 2026-12-18** (`docs/d07-financeiro.md`) |
| D-08 | Planos, assinaturas e cobrança do SaaS | M4 | **Decidida em 2026-12-18** (`docs/d08-planos-assinaturas.md`) |
| D-09 | Rastreamento do entregador (finalidade, janela, intervalo, retenção, base legal) | M4 | **Decidida em 2026-12-18** (`docs/d09-rastreamento.md`); produção só após análise jurídica |
| D-10 | Hospedagem/nuvem e orçamento mensal (era D-07) | M5/M6 | Decidir antes da homologação |
| D-11 | Mudança de stack (era D-08) | — | Nenhuma: a stack já está aprovada |

Nenhuma das decisões pendentes impede o M1; elas bloqueiam marcos posteriores.

## 3. Riscos identificados

| ID | Risco | Probabilidade / impacto | Mitigação |
|---|---|---|---|
| R-01 | Caminho com "Á" pode confundir alguma ferramenta | Baixa / baixo | Tratar caso a caso se aparecer. O projeto permanece na pasta atual |
| R-02 | **Docker parado.** Sem ele não há Postgres/PostGIS, e os testes de RLS e isolamento do M1 ficariam sem executar | Média / alto | Docker Desktop iniciado e confirmado (server 29.9.3). Se cair, os gates de banco ficam BLOCKED |
| R-03 | Compatibilidade **OR-Tools × versão do Python** | Média / médio | O serviço Python roda em container com imagem fixada. Conferir as wheels no PyPI no M3 |
| R-04 | Escopo muito grande (H1 completo) com equipe de 1 pessoa + IA | Alta / alto | Incrementos verticais. Não declarar o M1 como produto comercial |
| R-05 | RLS configurado de forma errada (dono da tabela ou superusuário burla a política) | Média / crítico | Papéis separados (migração × aplicação), `FORCE RLS` e testes rodando com o papel da aplicação |
| R-06 | Vazamento de contexto de tenant entre conexões do pool | Média / crítico | `set_config('app.tenant_id', ..., true)` **por transação**. A política nega acesso quando o contexto está ausente |
| R-07 | Custos de provedores de mapas sem teto | Média / alto (M2) | Orçamento por tenant e global, definido antes de integrar |
| R-08 | PWA não garante rastreamento em segundo plano / tela bloqueada | Alta / médio | Não prometer. Matriz de suporte real no M4 |

## 4. Metas propostas (não aprovadas)

Essas metas são **propostas** e precisam de aprovação do dono:
- API do painel: p95 < 300 ms para leituras e < 500 ms para comandos, com o volume da H-06, em ambiente de homologação.
- Disponibilidade do piloto: sem SLA formal. No H1: 99,5% mensal (proposta).
- RPO 15 min / RTO 4 h no H1 (aprovados pelo dono em 2026-12-19; ver `m5-homologacao.md`).

## 5. Primeiro incremento — M1 (fundação e fluxo piloto)

Fluxo vertical: **tenant → usuários → cliente → endereço confirmado → pedido → atribuição manual → entregador conclui → auditoria.**

### Requisitos do M1

| ID | Descrição | Critério de aceite | Evidência esperada |
|---|---|---|---|
| RQ-M1-01 | Tenant e isolamento: `tenant_id` em toda tabela privada, RLS com `FORCE`, papel de aplicação sem `BYPASSRLS` e sem ser dono das tabelas, FKs compostas `(tenant_id, id)` | Um tenant não lê, não relaciona e não altera dados de outro, mesmo enviando IDs válidos. Sem contexto de tenant, a consulta retorna vazio ou é negada | Teste de integração rodando com o papel da aplicação (cenário crítico 1) |
| RQ-M1-02 | Autenticação: senha Argon2id, sessões revogáveis, rate limit no login | Login, logout e revogação funcionam. Sessão revogada é rejeitada no próximo request | Testes de API |
| RQ-M1-03 | Perfis e permissões: proprietário, gerente, despachante, atendente, entregador (matriz por ação) | Cada endpoint verifica a permissão no servidor. O entregador só vê as próprias entregas | Teste de matriz de permissões |
| RQ-M1-04 | Clientes com múltiplos endereços | CRUD e busca. Nada de fusão automática por telefone | Testes de API + tela |
| RQ-M1-05 | Endereço confirmado: texto, referência, coordenadas manuais, fonte = `manual`, qualidade declarada | O pedido guarda um **snapshot** do endereço. Alterar o cadastro não muda o pedido em andamento | Teste do cenário crítico 7 |
| RQ-M1-06 | Pedidos: itens, valores em centavos, taxa, forma e situação de pagamento (apenas registro), estados, cancelamento com histórico | Máquina de estados validada no servidor. Cancelar não apaga nada | Testes unitários da máquina de estados |
| RQ-M1-07 | Entregadores: cadastro, vínculo com usuário, disponibilidade | A disponibilidade é revalidada no momento da atribuição | Teste |
| RQ-M1-08 | Entrega e atribuição manual com controle de concorrência | Dois despachantes atribuindo ao mesmo tempo: apenas um vence, o outro recebe conflito explícito | Teste concorrente (cenário crítico 2) |
| RQ-M1-09 | Comandos idempotentes (`Idempotency-Key`) para atribuir, coletar e concluir | Um reenvio não duplica o efeito. A mesma chave com conteúdo diferente gera erro | Teste (cenário crítico 6) |
| RQ-M1-10 | Fluxo mínimo do entregador (web responsiva): lista de entregas, coletar, sair, concluir, informar insucesso | Estados respeitam a máquina. Uma entrega cancelada não pode ser concluída | Teste + verificação no navegador |
| RQ-M1-11 | Auditoria: quem, quando, o quê, antes e depois, em ações de impacto | Registro imutável pelo papel da aplicação (somente insert) | Teste |
| RQ-M1-12 | Sessão revogada com comandos atrasados | Comando de sessão revogada é rejeitado sem efeito | Teste (cenário crítico 10) |
| RQ-M1-13 | OpenAPI 3.1 dos endpoints do M1 | O contrato valida, e os handlers batem com ele | Validação do spec em CI |

**Fora do M1 (vai para marcos seguintes):** LAI/geocodificação (M2), mapa com provedor (M2), roteirização (M3), offline e rastreamento (M4), financeiro e assinaturas (M4) e WebSocket (entra no M1 só se o painel precisar de atualização ao vivo; até lá, polling identificado).

### Estrutura de repositório proposta
```
delivery/
  backend/        Go (monólito modular: tenancy, access, customers, orders, couriers, deliveries, audit)
  frontend/       Vue 3 + TS (painel + visão do entregador)
  optimizer/      Python + OR-Tools (entra no M3)
  db/migrations/  SQL versionado
  api/openapi.yaml
  deploy/         docker-compose de desenvolvimento
  docs/
```

## 6. Ferramentas e checklist
- Versões de bibliotecas (pgx, ferramenta de migração, roteador HTTP, Vite/Vue) serão fixadas depois de consultar a documentação atual, no início do M1.
- O checklist de 20 itens de site **não se aplica** ao M0 (não há site). Aplica-se apenas a páginas públicas/landing que venham a existir. O painel autenticado segue as regras de UX e acessibilidade da seção 19.
- A orquestração por equipe não foi usada: o dono não acionou o coordenador.
