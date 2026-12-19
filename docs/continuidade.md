# Registro de continuidade

- **Objetivo:** plataforma SaaS multi-tenant de gestão operacional de delivery (diretriz: `prompt_mestre_delivery_v3.md`).
- **Agora (2026-12-19):** M4 concluído (D-07, D-08 e D-09 feitas; rastreamento desligado por padrão). **M5 (homologação) iniciado:** inventário dos 12 cenários críticos e dos gates, e ensaio de restauração local (PASS, RTO ~40 s nesta máquina) em `docs/m5-homologacao.md`. Decisões do dono registradas (D-10 depois; RPO 15 min / RTO 4 h aprovados; meta de carga; aparelhos). Teste de carga a 3× a meta do piloto: PASS nesta máquina (`backend/cmd/loadtest`). Segurança (parte 3): ZAP, todas as rotas por perfil, segredos, fuzzing e `npm audit` PASS, 2 defeitos corrigidos; Go atualizado para 1.27.5 e `x/net` v0.64.0, `govulncheck` sem falhas. Resiliência (parte 4): banco travado e fora do ar e reinício da API PASS com `deploy/resilience-drill.ps1`; corrigido: banco travado prendia a API (agora prazo de 15 s e 503). Próximo: acessibilidade e compatibilidade. O prompt mestre não está mais em `Área de Trabalho\prompt_mestre_delivery_v3.md`; o texto v3 continua o mesmo.
- **Marco atual:** M1 **aceito pelo dono em 2026-12-06**. **M2 (geointeligência) em desenvolvimento:** partes 1, 1b, 2a, 2b, 2c e 3a feitas (base local de endereços, busca, correções privadas, proveniência, base oficial de Croatá-CE, ponto da porta salvo pelo entregador com revisão humana, retenção de 180 dias, medição da qualidade, mapa Geoapify com marcador manual, ruas de Croatá). Falta só o autocomplete externo (se as métricas pedirem). **M3 (roteirização) em desenvolvimento:** partes 1 (proposta de rotas com aplicação manual) e 2 (motor OR-Tools) feitas.
- **Repositório:** pasta atual (OneDrive desativado; os projetos ficam aqui sempre). Git em `main`; remoto `origin` = `github.com/MayconMeneses/Delivery` (público). Commits: M1, M2 parte 1, 1b e 2a, todos no remoto.
- **Envio:** em 2026-12-07 o dono trocou o remoto para `github.com/MayconMeneses/Delivery` (conta já autenticada neste computador); `main` enviado e conferido com `git ls-remote`. O repositório antigo `mayconprogramacao1-cmd/Delivery` ficou vazio, com convite pendente para MayconMeneses.
- **Autorizações:** desenvolver conforme a diretriz. Desde 2026-12-07 o dono autoriza commit e envio ao repositório acima ao fim de cada etapa, sem pedir, seguindo depois para a próxima fase. Downloads de arquivos, custos, provedores e acessos novos continuam pedindo decisão.
- **Decisões:** D-02 resolvida: região inicial **Croatá-CE**. D-03 resolvida em 2026-12-07: **Geoapify** (mapa de fundo com dados OSM, camada grátis), sem geocodificação externa por enquanto. Ver `docs/d03-provedor-mapas.md`.

## Feito em 2026-12-06 (M1, parte 1)

| Requisito | Estado | Evidência |
|---|---|---|
| RQ-M1-01 Tenant + RLS + FKs compostas | implementado e validado | `TestAppRoleAndRLSConfiguration`, `TestCrossTenantIsolation` |
| RQ-M1-02 Autenticação | implementado e validado (camada de serviço): Argon2id, login, sessão com token só em hash, logout, revogação, limite por e-mail e por IP; MFA e recuperação de senha pendentes | `TestPasswordHashAndVerify`, `TestLoginAndLogout`, `TestLoginRateLimit` |
| RQ-M1-03 Permissões por perfil | matriz por ação implementada e aplicada em `auth.InSession` | `internal/access/permissions_test.go`, `TestPermissionMatrixEnforcedPerSession` |
| RQ-M1-04 Clientes e endereços | implementado e validado (parte 5): criar, buscar, editar com versão, listar endereços, editar e arquivar endereço | `TestHTTPPilotFlow` |
| RQ-M1-05 Snapshot do endereço | implementado e validado | `TestAddressChangeKeepsOrderSnapshot` |
| RQ-M1-06 Pedidos, centavos, cancelamento | implementado e validado | `TestSubtotal`, `TestCanAdvance`, `TestCancelBeforePickupPreservesHistory` |
| RQ-M1-07 Entregadores e disponibilidade | implementado e validado | `TestAssignRevalidatesCourierAvailability` |
| RQ-M1-08 Atribuição concorrente | implementado e validado | `TestConcurrentAssignment` (5 rodadas por execução) |
| RQ-M1-09 Idempotência | implementado e validado | `TestIdempotentAssignment` |
| RQ-M1-10 Fluxo do entregador | domínio, API e tela validados (navegador, 375 px) | `TestPilotFlowAndStateRules`, `TestDeliveryFailure` |
| Corrida cancelamento × coleta | corrigido e validado (havia deadlock 40P01) | `TestConcurrentCancelVsPickup` (5 rodadas por execução) |
| RQ-M1-11 Auditoria imutável para a app | implementado e validado | `TestPilotFlowAndStateRules` (UPDATE e DELETE negados) |
| RQ-M1-12 Sessão revogada + comandos atrasados | implementado e validado | `TestRevokedSessionRejectsLateCommands`, `TestRevocationRacesWithCommand` (5 rodadas; os dois desfechos observados) |
| RQ-M1-13 OpenAPI 3.1 | implementado e validado: `backend/api/openapi.yaml`, servido em `/api/v1/openapi.yaml` | `TestOpenAPIMatchesRoutes`, `TestOpenAPIDocumentIsValid` + controle negativo, toda resposta dos testes HTTP validada contra o contrato (parte 5) |

Verificações executadas: `gofmt`, `go vet ./...`, `go test ./...` com banco obrigatório, `go test -race ./internal/...` e cenários repetidos 3 vezes (30/30 PASS: 10 testes × 3). Sem banco, os testes de integração **falham**; `DELIVERY_SKIP_DB=1` pula de forma explícita (NOT_RUN). Banco: `postgis/postgis:17-3.5` via `deploy/docker-compose.yml` (porta 5433).
Não executado: `govulncheck` e fuzzing.

## Feito em 2026-12-06 (M1, parte 2: login, sessões, permissões)
- Migração `00002_sessions.sql`: tabelas `sessions` e `login_throttle` com RLS forçado; leitura de `users` liberada só para o e-mail que o backend nomeia no login (`app.auth_email`).
- `internal/auth`: `Login`, `InSession` (valida sessão + permissão na MESMA transação do comando, com `FOR SHARE` na sessão e no vínculo), `Logout`, `RevokeSession`, `RevokeUserSessions`.
- `internal/access/permissions.go`: matriz perfil × ação, negação por padrão.
- Verificações: `go vet` limpo; `go test -race ./...` ok; cenários 3 vezes = 45/45 PASS (15 testes × 3).
- Não executado: `govulncheck`, fuzzing.

## Feito em 2026-12-06 (M1, parte 3: API HTTP)
- `internal/httpapi`: 27 rotas em `net/http`; erros RFC 9457; corpo máximo de 1 MiB e campos desconhecidos recusados; cabeçalhos de segurança; log JSON por requisição com `X-Request-ID`, sem corpo.
- Sessão em cookie HttpOnly + SameSite=Strict (Secure configurável). CSRF: métodos que alteram estado exigem `X-CSRF-Protection: 1` e, se houver `Origin`, ela precisa estar na lista permitida.
- Comandos POST de domínio exigem `Idempotency-Key`; reenvio devolve a resposta original com `Idempotent-Replayed: true`.
- Novas consultas: painel de pedidos em aberto (`orders.ListActive`), lista de entregadores, tarefas do entregador (`courierview`, só o necessário para entregar).
- Entregador: altera só a própria situação (available/offline) e só vê as próprias entregas (as outras aparecem como 404).
- `cmd/api`: servidor com timeouts e desligamento gracioso. Smoke test real: `/healthz` 200, OpenAPI 200, `/api/v1/me` sem sessão 401.
- Verificações: `go vet` limpo; `go test -race ./...` ok; cenários 3 vezes = 54/54 PASS (18 testes × 3), incluindo `TestHTTPAuthCSRFAndHeaders` e `TestHTTPPilotFlow`.
- Não executado: `govulncheck`, fuzzing, validação do YAML por ferramenta OpenAPI externa (só a paridade de rotas foi testada).

## Feito em 2026-12-06 (M1, parte 4: telas)
- `frontend/`: Vue 3.5 + TypeScript 6 + Vite 8 + vue-router 5; sem biblioteca de UI.
- Telas: login (mensagens para senha errada, limite de tentativas e sessão expirada), painel de pedidos (filtros, novo pedido com busca/cadastro de cliente e endereço, itens em reais convertidos para centavos sem ponto flutuante, preparo, atribuição/reatribuição, cancelamento com motivo, aviso de conflito de versão, atualização a cada 15 s) e visão do entregador (situação disponível/offline, tarefas com endereço, referência, ligar, abrir no mapa via `geo:`, valor a cobrar, coletar, sair, entregar, insucesso com motivo).
- Chave de idempotência por intenção (`lib/intent.ts`): falha de rede mantém a chave para o reenvio; sucesso ou erro definitivo troca.
- Backend: novas rotas `GET /customers/{id}/addresses` e `GET /courier/me`; `customer_name` no painel; comando `cmd/seed` (dados fictícios; senha via `DELIVERY_SEED_PASSWORD`, guardada localmente em `deploy/dev-seed.local.env`, fora do Git).
- Verificações: `vue-tsc` limpo; Vitest 27/27 (inclui bug real corrigido: "12,3,4" era aceito como valor); `vite build` ok; Go `go test -race ./...` ok.
- Teste no navegador embutido (localhost): senha errada → mensagem; login do dono → painel; novo pedido R$ 45,90 + R$ 7,00 = R$ 52,90; atribuição; pronto; logout; login do entregador em 375 px → coletar, sair, entregar → lista vazia; entregador abrindo /painel é levado a /entregador. Corrigido no caminho: estouro horizontal nos cartões e na linha de itens.
- Não verificado: leitor de tela, contraste medido por ferramenta, navegadores além do Chromium embutido, fila offline real (hoje só reenvio manual seguro), tempo real (polling).

## Feito em 2026-12-06 (M1, parte 5: pendências antes do aceite)
- **Vulnerabilidades:** `govulncheck` achou 8 falhas da biblioteca padrão do go1.27.0; corrigido fixando `toolchain go1.27.4` no `go.mod`; nova varredura: nenhuma vulnerabilidade. `npm audit`: 0. Nesta rodada final o `govulncheck` não pôde ser repetido (o bloqueio de permissões negou baixar a ferramenta via `go run ...@latest`); as dependências não mudaram desde a varredura limpa.
- **OpenAPI por ferramenta:** `libopenapi-validator` v0.16.5 (biblioteca Go fixada no `go.mod`; o `npx @redocly/cli` foi negado pelo bloqueio de permissões). `TestOpenAPIDocumentIsValid` (metaesquema 3.1) com controle negativo; toda resposta real dos testes HTTP é validada contra o contrato. Divergências achadas e corrigidas: esquema `Address` recusava o próprio `id`; códigos 403/422 sem documentação (todas as 29 operações têm resposta `default` Problem). Resultado: 0 violações.
- **Fuzzing (60 s cada):** `FuzzDecode` (decodificador JSON da API) 394.876 execuções, PASS; `FuzzSubtotal` (soma em centavos conferida com `big.Int`) 888.058 execuções, PASS. Teste extra: corpo acima de 1 MiB recusado.
- **Acessibilidade:** Lighthouse acessibilidade 100 em login (celular), painel com formulário (desktop), painel com cartão de pedido e visão do entregador (375 px). Teclado: ordem de Tab lógica e foco visível em todos os controles. Corrigido no caminho: favicon ausente (404 no console) e `robots.txt` inválido (caía no SPA); Boas práticas 100.
- **Lacuna do RQ-M1-04 fechada:** `PUT /customers/{id}` (edição com `expected_version`, versão antiga → 409) e `POST /addresses/{id}/archive` (repetir → 409; endereço arquivado some da lista; pedido já entregue mantém o snapshot). Busca de clientes agora escapa `%`, `_` e `\` (antes `%` digitado virava curinga).
- **Verificações finais:** `gofmt` limpo, `go vet` limpo, `go test -race ./...` com banco obrigatório ok, cenários 3 vezes = 54/54 PASS (18 testes × 3); frontend `vue-tsc` limpo, Vitest 27/27, `vite build` ok, `npm audit` 0.

## Relatório de aceite do M1

| Requisito | Estado | Evidência principal |
|---|---|---|
| RQ-M1-01 Tenant, RLS, FKs compostas | PASS | `TestAppRoleAndRLSConfiguration`, `TestCrossTenantIsolation`, 404 entre tenants nos testes HTTP |
| RQ-M1-02 Autenticação | PASS no escopo do M1 (MFA e recuperação de senha ficam para depois) | `TestLoginAndLogout`, `TestLoginRateLimit`, tela de login no navegador |
| RQ-M1-03 Permissões por perfil | PASS | `permissions_test.go`, `TestPermissionMatrixEnforcedPerSession` |
| RQ-M1-04 Clientes e endereços | PASS | `TestHTTPPilotFlow` |
| RQ-M1-05 Snapshot do endereço | PASS | `TestAddressChangeKeepsOrderSnapshot`, arquivamento em `TestHTTPPilotFlow` |
| RQ-M1-06 Pedidos em centavos, cancelamento | PASS | `TestSubtotal`, `FuzzSubtotal`, `TestCancelBeforePickupPreservesHistory` |
| RQ-M1-07 Entregadores e disponibilidade | PASS | `TestAssignRevalidatesCourierAvailability` |
| RQ-M1-08 Atribuição concorrente | PASS | `TestConcurrentAssignment` |
| RQ-M1-09 Idempotência | PASS | `TestIdempotentAssignment`, reenvio em `TestHTTPPilotFlow` |
| RQ-M1-10 Fluxo do entregador | PASS | `TestPilotFlowAndStateRules`, `TestDeliveryFailure`, navegador em 375 px |
| RQ-M1-11 Auditoria imutável | PASS | `TestPilotFlowAndStateRules` |
| RQ-M1-12 Sessão revogada × comando atrasado | PASS | `TestRevokedSessionRejectsLateCommands`, `TestRevocationRacesWithCommand` |
| RQ-M1-13 OpenAPI 3.1 | PASS | paridade de rotas, validação do documento e das respostas |

NOT_RUN (não é aprovação): leitor de tela; navegadores além do Chromium; repetição final do `govulncheck` nesta rodada; teste de carga; fila offline real e tempo real (escopo do M2).

## Feito em 2026-12-07 (M2, parte 1: LAI sem provedor externo)
- **Migração `00003_lai.sql` (só acrescenta):** extensões `unaccent` e `pg_trgm` (confiáveis; o migrator, dono do banco, cria). Função `app.lai_norm` (minúsculas, sem acento, sem pontuação, abreviações expandidas: R., Av., Tv., Al., Est., Pç., Rod., Vl., Jd., Pq., Sta., Sto., Dr.). Texto original e normalizado em colunas separadas, com índices trigram.
- **Base global** (`lai_localities`, `lai_streets`, `lai_aliases`): sem `tenant_id` e sem dado pessoal; proveniência e licença obrigatórias em cada linha. RLS forçado só com política de leitura; a carga exige o papel `delivery_migrator` E a marca de transação `app.lai_loader = 'on'`. A aplicação não escreve ali (teste: INSERT, UPDATE e DELETE negados).
- **Correções privadas** (`lai_corrections`): por tenant, RLS forçado, presas a uma rua ou localidade conhecida. Nunca vão para a base global por esse caminho. Teste: correção do tenant A invisível para B, e B não consegue usá-la como origem de endereço.
- **Busca** (`GET /api/v1/lai/search`): correções do estabelecimento, depois ruas e localidades (com apelidos); tolera acento, abreviação e erro de digitação; separa o número digitado no fim (`number_hint`). Força categórica: "forte" = `word_similarity` ≥ 0,8 depois da normalização (critério documentado; sem percentual exposto).
- **Provedor externo:** interface própria `lai.Provider`, chamada FORA da transação, com prazo de 3 s e só sem resultado forte; falha vira `provider.status = unavailable` sem derrubar a busca. **Nenhum adaptador real** (custo e licença = D-03). Endereço com origem `provider` é recusado até lá.
- **Proveniência no endereço:** `source` (manual, lai, correction), `source_ref` (sugestão escolhida), `precision` calculada no servidor (point, street, locality, unknown) e `located_at`. Precisão "street" = algum ponto da rua, nunca a porta. Rua sem ponto não ganha coordenada inventada.
- **Tela:** busca de endereço no novo pedido, com sugestões em lista, escolha explícita (nada é escolhido sozinho), preenchimento de rua, bairro, cidade, UF, CEP e número digitado; ao editar rua, bairro, cidade ou UF depois da escolha, a origem volta a ser manual e o ponto é descartado. Campo CEP adicionado.
- **Defeito do M1 corrigido:** salvar endereço novo pela tela enviava o campo interno `open`; a API recusa campos desconhecidos, então essa ação falhava (o teste de navegador do M1 usou endereço existente). Agora o envio contém só os campos do contrato.
- `cmd/seed-lai`: base FICTÍCIA ("Cidade Demonstração") para desenvolvimento.
- **Verificações:** `gofmt`/`go vet` limpos; `go test -race ./...` ok; cenários 3 vezes = 72/72 PASS (24 testes × 3); contrato OpenAPI valida todas as respostas, inclusive as novas; frontend `vue-tsc` limpo, Vitest 34/34, build ok. Navegador (localhost, dados fictícios): "av dr antonio ficticio 250" → sugestão escolhida → endereço salvo (201) com origem `lai`, precisão `street`, qualidade aproximada e coordenadas na ordem certa (conferido no banco); "rua das flroes" → Rua das Flores; texto sem relação → pede preenchimento manual; 375 px sem rolagem horizontal.
- **Ocorrência sem causa confirmada:** durante a reaplicação da migração no banco de teste, um processo do PostgreSQL saiu com código 2 e o servidor se recuperou sozinho. Não se repetiu em nenhuma das rodadas seguintes. Fica em observação.
- **Não executado / bloqueado:** mapa com marcador arrastável (BLOQUEADO por D-03: até os tiles públicos do OSM têm política de uso); provedor real; Lighthouse nas telas novas; métricas de acerto por região (precisam de uso real, §13).

## Feito em 2026-12-07 (M2, parte 1b: base oficial de Croatá-CE)
- **D-02 decidida pelo dono:** Croatá, Ceará, na Serra da Ibiapaba.
- Município e 8 distritos oficiais da API de Localidades do IBGE (Croatá, Barra do Sotero, Betânia, Lagoa da Cruz, Repartição, Santa Tereza, Vista Alegre, São Roque) versionados em `backend/internal/lai/data/ibge-2304236-croata-ce.json` com fonte, licença ("dados públicos de livre utilização, citada a fonte") e data. **Sem coordenadas:** a API não traz pontos e nenhum foi inventado; endereço escolhido por distrito fica "sem localização" até haver marcador.
- `cmd/load-lai` carrega os dados oficiais (idempotente, papel migrator). Carregado no banco de desenvolvimento.
- **Busca melhorada:** a similaridade agora vale nos dois sentidos, então texto com palavras a mais ("betânia croatá", "sitio em betania", "rua 2, barra do sotero") encontra o distrito. Esse sentido não usa índice; aceitável para a base de um município, revisar quando crescer.
- Verificações: `go test -race ./...` ok; cenários 3 vezes = 75/75 PASS (25 testes × 3); navegador (localhost) confirmou as buscas acima e que texto sem relação não sugere nada.
- **Ainda não há ruas reais de Croatá.** Fontes possíveis: Cadastro Nacional de Endereços para Fins Estatísticos (CNEFE, IBGE, dados abertos) ou OpenStreetMap (licença ODbL, parte da D-03). Baixar e importar arquivo grande exige a sua autorização.

## Feito em 2026-12-07 (M2, parte 2a: ponto da porta salvo pelo entregador)
- Migration `00004_address_observations.sql`: `app.address_observations` (um ponto por entrega, `UNIQUE (tenant_id, delivery_id)`, precisão entre 0 e 1000 m, status pendente/aceito/recusado, RLS forçada) e `customer_addresses.location_accuracy_m`.
- Módulo `observations`: o entregador salva o ponto só com toque explícito, só na entrega atribuída a ele, em rota ou até 30 min depois de entregue. Segundo ponto da mesma entrega = 409.
- Revisão humana: nova permissão `addresses.review_location` (dono, gerente, despachante). Aceitar troca a localização do endereço para precisão `point`, qualidade aproximada, com a precisão do GPS registrada; pedidos antigos não mudam (snapshot). Recusar só fecha a observação. Tudo auditado.
- API: `POST /api/v1/deliveries/{id}/location`, `GET /api/v1/address-observations`, `POST /api/v1/address-observations/{id}/review`, no contrato OpenAPI.
- Telas: botão "Salvar localização da porta" no cartão do entregador (em rota), com mensagens para permissão negada, tempo esgotado e precisão ruim; painel "Localizações para revisar" com Aceitar/Recusar e link para conferir o ponto.
- **LGPD:** não é rastreamento. Um ponto por entrega, só com toque do entregador, finalidade escrita na tela (melhorar o endereço do cliente). Retenção: 180 dias para pontos pendentes/recusados (feito na parte 2b, abaixo).
- Em produção a geolocalização do navegador exige HTTPS.
- Verificações: gofmt e vet limpos; `go test -race ./...` 64 PASS; cenários 3 vezes = 111 PASS; frontend 40 testes PASS e build ok. Navegador (localhost, GPS simulado): negação mostra a mensagem e mantém "Entreguei"; sucesso salva (precisão 12 m), botão some; dono vê o ponto a 15 m do atual, aceita; banco confirma `accepted|point|approximate|12.4` e as três entradas de auditoria.
- NOT_RUN: GPS real em celular; leitor de tela.

## Feito em 2026-12-07 (M2, parte 2b: retenção dos pontos da porta)
- Migration `00005_observation_retention.sql`: políticas `retention_purge` (DELETE) e `retention_purge_read` (SELECT, exigida pelo PostgreSQL para DELETE com filtro), só para `delivery_migrator`, só com a marca `app.retention_purge` da transação e só para pontos pendentes/recusados com mais de 180 dias. Ponto aceito fica (é a origem da localização do endereço). A aplicação não tem permissão de apagar.
- `observations.PurgeExpired` e o comando `cmd/purge-observations` (papel migrator, conta por tenant, sem dados pessoais na saída). **Agendamento diário ainda não configurado:** depende de onde o sistema for hospedado (M7).
- Verificações: teste `TestObservationRetentionPurge` cobre pendente 200 dias e recusado 181 dias (apagados), aceito 400 dias, pendente recente e pendente 179 dias (mantidos), app sem permissão, migrator sem a marca não apaga, segunda execução não apaga nada. `go test -race ./...` sem falhas; cenários 3 vezes PASS; banco de desenvolvimento migrado e comando rodado (total 0).

## Feito em 2026-12-07 (M2, parte 2c: medição da qualidade dos endereços)
- Migration `00006_observation_error.sql`: `address_observations.prev_distance_m`. Na revisão, antes de aceitar, guarda a distância entre a localização que o endereço tinha e o ponto da porta (aceitar sobrescreve a localização antiga). NULL = endereço sem localização antes. Pontos revisados antes desta migration ficam sem medida.
- Pacote `addressmetrics` e `GET /api/v1/address-metrics?days=1..365` (padrão 30), permissão `addresses.review_location`. Só contagens e metros, sem nomes, telefones nem texto digitado:
  - endereços novos por origem (escolhido na busca, digitado à mão, correção, fornecedor) e por precisão (porta, centro da rua, centro do bairro/distrito, sem localização);
  - as mesmas contagens por cidade (até 20);
  - pontos da porta aceitos/recusados/pendentes e **erro medido**: mediana e percentil 90 da distância, em metros. Não é percentual de confiança;
  - correções privadas ativas criadas no período.
- Buscas não são contadas: a busca dispara a cada pausa da digitação, então contar requisições mediria digitação, não resultado. A medida é feita no resultado (o endereço salvo).
- Painel: quadro recolhível "Qualidade dos endereços" (carrega só ao abrir; períodos 7/30/90 dias).
- Verificações: `TestHTTPAddressMetrics` (contrato OpenAPI validado; entregador recebe 403; período inválido 422; ponto aceito a ~15 m do anterior gera mediana entre 10 e 20 m; outro tenant não vê nada). `go test -race ./...` sem falhas; cenários 3 vezes PASS; frontend 44 testes e build ok. Navegador (localhost): quadro mostra os dados do banco de desenvolvimento; em 375 px sem rolagem horizontal (a tabela tinha alargado a página e foi corrigida).
- NOT_RUN: leitor de tela.

## Feito em 2026-12-07 (M2, parte 3a: mapa Geoapify e marcador manual)
- **D-03 decidida pelo dono:** Geoapify (recomendação do dossiê).
- Frontend: Leaflet 1.9.4 (versão fixa) com as imagens `osm-bright` da Geoapify e a atribuição do exemplo oficial (Geoapify, OpenMapTiles, OpenStreetMap). O Leaflet só é baixado quando um mapa abre (arquivo separado, ~43 kB gzip).
- Chave em `VITE_GEOAPIFY_KEY` (`frontend/.env.local`, fora do Git; modelo `.env.example`). Chave de mapa no navegador é sempre visível: **restringir ao domínio** no painel da Geoapify. Sem chave, tudo funciona sem mapa e as telas avisam.
- Novo pedido: "Marcar a porta no mapa" abre o mapa (no ponto da sugestão ou no centro configurado em `VITE_MAP_DEFAULT_CENTER`); clique ou "Marcar o centro do mapa" (teclado) escolhe o ponto; só "Confirmar este ponto" grava no formulário. O servidor já tratava `location_confirmed` como precisão `point` e qualidade `confirmed_manual` (sem mudança no backend). Mudar rua/bairro/cidade de uma sugestão descarta também o ponto marcado.
- Revisão dos pontos da porta: "Ver no mapa" mostra o ponto do entregador (com o círculo de precisão do GPS) e a localização atual; sem chave, continua o link externo.
- Produção: a política de segurança de conteúdo (CSP) do site do painel precisa liberar `https://maps.geoapify.com` para imagens (o site do painel ainda não tem CSP própria; entra no M7).
- Verificações: 52 testes de frontend PASS (novos: configuração do mapa e marcador); checagem de tipos e build ok. Navegador (localhost): sem chave aparece o aviso e o botão some; com chave **falsa** de teste o Leaflet abriu com a atribuição, o clique marcou o ponto, confirmar e salvar gravou `manual|point|confirmed_manual` com a coordenada clicada (conferido no banco); em 375 px sem rolagem horizontal e o botão de teclado funciona.
- NOT_RUN: mapa na revisão de pontos no navegador (não havia ponto pendente; coberto só por checagem de tipos); leitor de tela.
- **Chave real (2026-12-10): PASS no localhost.** Mapa de Croatá carregado, porta marcada e confirmada na tela; endereço gravado com `precision=point` e `quality=confirmed_manual`.
- Chave falsa, explicada: algumas imagens (ex.: Brasil inteiro) respondem 200 até sem chave, PROVÁVEL cache; em zoom alto, chave real = 200 e falsa ou ausente = 401. Ver o mapa aberto **não prova** que a chave vale: testar em zoom 17+.
- Restrição por endereço (`http://localhost:5173/`): Referer de outro site = 401, mas pedido **sem Referer = 200**. Reduz o uso indevido, não impede; acompanhar o consumo no painel. No M7, incluir o domínio real.
- `vite.config.ts`: porta 8080 ocupada por outro programa? `DELIVERY_API_URL` em `frontend/.env.development.local` (fora do Git) aponta para outra porta da API.

### Decisões pedidas ao dono
- **Numeração (2026-12-16):** D-05 e D-06 do M0 (financeiro e planos) viraram D-07 e D-08, porque os números foram usados no M3; hospedagem passou a D-10 e stack a D-11 (tabela em `m0-diagnostico.md`).
- **D-07, D-08, D-09 (M4):** financeiro, planos/assinaturas e rastreamento; dossiês em `docs/d07-financeiro.md`, `docs/d08-planos-assinaturas.md`, `docs/d09-rastreamento.md`.
- **D-02, região inicial:** resolvida (Croatá-CE).
- **D-03, provedor de mapas e geocodificação:** dossiê com fontes oficiais e recomendação em `docs/d03-provedor-mapas.md` (2026-12-07). Resumo anterior: agora avaliar para Croatá, município pequeno e com área rural grande, onde a cobertura de qualquer provedor tende a ser fraca. Opções a comparar quando a região estiver definida, conferindo preço, licença, cache e retenção nas fontes oficiais antes de recomendar:
  1. Google Maps Platform (Geocoding/Places): boa cobertura no Brasil; cobrança por uso; termos restringem cache e exibição em mapa de outro fornecedor.
  2. Fornecedor com dados OpenStreetMap (Nominatim/Photon operado por terceiros, ou instância própria): licença ODbL (atribuição e compartilhamento pela mesma licença em bases derivadas); qualidade varia muito por cidade. A instância pública do Nominatim não pode ser usada para autocomplete (§14).
  3. Só base local + marcador manual no início: custo zero de provedor, mais trabalho de curadoria; exige ao menos os tiles do mapa (também é decisão de fornecedor).

## Feito em 2026-12-10 (M2, ruas de Croatá: CNEFE do IBGE)
- **Autorizado pelo dono.** Fonte: CNEFE, Censo 2022, `2304236_CROATA.zip` (222.502 bytes, SHA-256 `fb9b927a35f471e8c863159c3dc28ca3af05ae440370c3460289584b2ce107a1`). O CSV original **não** é versionado nem fica no banco.
- `cmd/build-cnefe` + `internal/cnefebuild`: agregam 11.219 endereços em **44 localidades e 256 ruas por bairro** (`internal/lai/data/cnefe/2304236.json`). Vias "sem denominação" ficam de fora. Coordenada só com 5+ endereços e lugar compacto, arredondada (~100 m): precisão de rua, nunca de porta.
- `cmd/load-lai` carrega (idempotente; origem `import`, `cnefe2022:<código>`). Para recarregar uma versão nova do arquivo será preciso um passo de atualização (não existe).
- **Regressão achada por teste e corrigida:** com as ruas, "são roque" listava só estradas e escondia o distrito. A ordenação passou a somar a semelhança do texto inteiro; correções da loja seguem na frente com a mesma nota.
- **Risco corrigido:** o mapa abria com o ponto aproximado da rua já marcado, e um clique o confirmaria como porta. Agora ele só posiciona o mapa (`initialMarker`).
- Verificações: testes de backend PASS (3 repetições); frontend 53 testes, tipos e build ok; navegador: busca, preenchimento, mapa e gravação ok.
- Limites: dados de 2022; nomes sem acento na fonte (só os certos foram acentuados); grafias duplicadas do IBGE (ex.: Luis/Luiz de Pinho) mantidas; dicionário de campos (XLS) baixado mas não lido (sem leitor instalado). Conferência dos nomes por quem conhece a cidade: NOT_RUN.

## Feito em 2026-12-10 (M3, parte 1: proposta de rotas)
- **Fluxo:** calcular gera uma proposta que não altera nada; só "Aplicar" (humano) atribui as entregas, tudo ou nada. Se a operação mudou no meio (pedido, entregador, ponto de saída, entrega nova), a aplicação é recusada (409) e nada é gravado.
- **Código:** `backend/migrations/00007_routing.sql`, `internal/routing`, `httpapi/routing.go`; tela `RoutePlanner.vue`; o entregador vê "Parada N" na ordem da rota.
- **Regras:** só pedido pronto e com ponto no mapa; só entregador disponível e sem entrega coletada; entrega já atribuída não troca de entregador. Quem fica de fora aparece com o motivo.
- **Provisório (D-04 aberta):** 5 paradas por entregador (1 a 20), 180 s por parada, penalidade de 300 s por entregador usado.
- **Limite importante:** distâncias e horários são **estimativas em linha reta** (fator 1,4), avisadas na tela; não seguem as ruas. O motor é uma heurística própria em Go, atrás de interfaces (`Solver`, `MatrixProvider`), para trocar depois por OR-Tools e distâncias reais.
- **Medido:** contra o ótimo por força bruta (30 casos de 7 entregas), pior caso 7,8% acima; 200 entregas e 50 entregadores em 1,9 s (orçamento 2 s, máquina de desenvolvimento).
- **Banco de desenvolvimento:** sob carga, a checagem de saúde do contêiner derrubava o Postgres (causa provável: ele era o PID 1 e herdava o `pg_isready` expirado). Corrigido com `init: true` e checagem mais folgada; testes falhavam por isso, não pelo código.
- **Defeitos propositais em `apply.go`:** os testes pegam a remoção das checagens de ponto de saída, entregas do entregador e estrutura. Remover uma a uma as de pedido, entregador, entrega ou "já aplicada" não é pego sozinho: outra camada ainda pode barrar; não foi provado caso a caso.
- **Navegador:** ponto de saída, cálculo, conflito, aplicação e ordem no entregador conferidos, no computador e em 375 px, com o usuário dono e um entregador.

## Feito em 2026-12-10 (M3, parte 2: motor OR-Tools)
- **Autorizado pelo dono.** `solver/`: serviço Python interno com OR-Tools 9.15.6755 (Apache 2.0). Dependências fixas com hash em `solver/requirements.lock`; sem vulnerabilidade listada no PyPI nesta data. O ambiente (`solver/.venv`, ~236 MB) não é versionado.
- **Nunca pior que antes:** a API roda o OR-Tools e a heurística própria ao mesmo tempo (`routing.BestOf`), valida e refaz as contas das duas e fica com a melhor. Motor fora do ar, lento ou com resposta errada: vale a heurística, com aviso no log.
- **Segurança:** só escuta em 127.0.0.1, exige segredo compartilhado, recebe apenas ids opacos, limites e a matriz (nada de nome, telefone, endereço ou coordenada). Dois cálculos por vez; acima disso responde 503.
- **Ligar:** `DELIVERY_SOLVER_URL` e `DELIVERY_SOLVER_TOKEN` na API. Sem eles, tudo funciona como antes.
- **Medido (máquina de desenvolvimento, linha reta):** em 16 casos de 5 a 40 entregas, melhor em 11, igual em 5, pior em 0; custo somado 4% menor. No extremo (200 entregas, 50 entregadores, 2 s) prevaleceu a heurística: o OR-Tools não ajuda nesse tamanho com esse prazo (não investigado).
- **Na aplicação:** plano feito pelo OR-Tools; com o serviço desligado, o plano saiu pela heurística.
- **Falta:** imagem de contêiner do serviço (NOT_RUN; baixa uma imagem Python, pedir autorização) e reinício automático em produção (M6/M7).

## Feito em 2026-12-14 (M3, parte 2b: distâncias pelas ruas, D-05)
- **Decisão do dono (D-05): OSRM próprio.** Serviço `osrm` no compose (perfil `rotas`, imagem fixada por hash, só em 127.0.0.1:5001, somente leitura, teto de 512 MiB). Mapa preparado por `deploy/osrm/preparar-mapa.ps1`: vias de Croatá e arredores via Overpass (© OpenStreetMap, ODbL), com estradas de terra incluídas (`delivery.lua`).
- **Ligar:** `DELIVERY_OSRM_URL=http://127.0.0.1:5001` na API. Sem ela, ou com o OSRM fora do ar ou lento (0,8 s), vale a linha reta, com aviso no log e na tela. A proposta informa `estimate_method` (`road_network` ou `straight_line_estimate`). O endereço do cliente não sai do servidor.
- **Limite:** o mapa do Nordeste inteiro passou do teto de memória do ambiente de desenvolvimento; usar só o recorte da região. Detalhes em `docs/d05-distancias-por-rua.md`.
- **Verificado:** testes do backend com banco, motor e OSRM reais (PASS); frontend (tipos, 56 testes, build: PASS); pela API, proposta pelas ruas com o OSRM ligado e em linha reta com ele desligado.
- **Falta:** conferir os dois avisos na tela (NOT_RUN, precisa de login do dono); conferir mãos e estradas de terra com quem conhece a cidade; atualizar o mapa de tempos em tempos (rodar o script de novo).

## Feito em 2026-12-14 (M3, parte 3: replanejar com entregadores na rua)
- **Política provisória** (detalhes e opções em `docs/d06-replanejamento.md`, decisão **D-06** do dono). Quem já está na rua entra no cálculo só com o que leva: a entrega a caminho fica congelada à frente, as coletadas podem mudar de ordem, pedido novo não entra na rota dele.
- **Sem GPS**, a partida é estimada (entrega a caminho, última concluída ou estabelecimento) e a tela diz isso.
- **Contrato `routing.v2`** (Go e Python): ponto de partida por entregador como índice da matriz. Propostas antigas (v1) passam a ser recusadas ao aplicar; basta calcular de novo.
- **Aplicação** recusa (409) se o entregador deu qualquer passo depois do cálculo; não muda o estado das entregas que ele leva; grava as congeladas na frente da nova revisão.
- OSRM: `--max-table-size 260` (saída + 200 entregas + 50 partidas); 251 pontos em ~0,5 s.
- **Verificado:** Python 17 testes; backend inteiro com banco, motor e OSRM reais (PASS); frontend: tipos, 57 testes e build (PASS). Teste de mutação na conferência de versão.
- **Observado:** uma falha isolada nos testes do Python (1 de 5 rodadas; não se repetiu em 3 rodadas seguidas; causa não identificada).
- **Falta:** decisões D-06 do dono; aviso e confirmação do entregador quando a rota muda (§16); conferir na tela (NOT_RUN).

## Feito em 2026-12-14 (M3: aviso e confirmação do entregador, §16)
- Migração `00008_route_acknowledgement.sql`: `routes.acknowledged_at` (vazio = pendente). Aplicada também no banco de desenvolvimento.
- API: `GET /api/v1/courier/route-notice`, `POST /api/v1/courier/routes/{id}/acknowledge`, `GET /api/v1/routes/active`.
- Tela: faixa com "Entendi" para o entregador; aviso no painel de quem não confirmou. Nada é bloqueado.
- **Verificado:** backend inteiro com banco, motor e OSRM reais (PASS); cenário HTTP cobre aviso, confirmação, repetição, rota de outro (404), revisão antiga (409), rota sem mudança e rota cumprida (some do aviso e do painel); mutações nas três regras foram pegas. A lista de entregas não depende do aviso. Frontend: tipos, 58 testes e build (PASS).
- **Não verificado:** na tela (NOT_RUN). Sem push no celular: o aviso só aparece com o app aberto.

## Feito em 2026-12-14 (M3: registro de cada replanejamento, §16)
- Migração `00009_replan_record.sql`: a proposta guarda o **motivo** (opcional; padrão "replanejamento manual"; até 200 caracteres) e as **diferenças** por entregador.
- **Diferenças:** o que entra, o que sai e se a ordem mudou, em relação à rota vigente.
- **Benefício esperado:** custo da ordem vigente comparado com o da proposta, no mesmo retrato. Só aparece quando as duas têm as mesmas entregas; senão a tela diz "não comparável".
- O motivo e as diferenças ficam fora do que vai para o motor Python e entram na auditoria da aplicação.
- Tela: campo "Motivo (opcional)" e, em cada rota proposta, o resumo do que muda.
- Teste novo do teto global de cálculos simultâneos (`TestPlannerGlobalLimit`).

## Feito em 2026-12-14 (M3: motor de rotas em contêiner com limites)
- Download autorizado pelo dono: imagem `python:3.14-slim`, fixada por digest em `solver/Dockerfile`; pacotes conferidos por hash.
- Serviço `solver` no compose (perfil `rotas`): 2 CPUs, 768 MiB sem swap, 64 processos, só leitura, sem root, sem capacidades, porta só em 127.0.0.1. Token lido de `deploy/dev-solver.local.env`.
- **Verificado:** limites conferidos dentro do contêiner (cgroup); API calcula com OR-Tools pelo contêiner; testes do motor real contra o contêiner (PASS; pico de 110 MiB); falta de memória forçada (100 MiB): processo de cálculo morto, heurística assumiu e o motor se recuperou.
- O processo solto do motor (`.venv`) foi substituído pelo contêiner no ambiente de desenvolvimento.

## Feito em 2026-12-14 (M4, parte 1: PWA do entregador e fila offline, §18)
- Requisitos, desenho e resultado em `docs/m4-parte1-offline.md`.
- Passos do entregador ficam numa fila no aparelho (IndexedDB) com chave de idempotência própria e versão prevista; enviados em ordem quando há rede; um passo recusado recusa os seguintes da mesma entrega; 401 guarda a fila e pede login; nada com mais de 12 h é enviado.
- Hora do aparelho (`device_at`) vai só para a auditoria. App instalável, abre sem rede (service worker só com o próprio app, nunca `/api`).
- **Verificado:** cenários HTTP, testes e mutações da fila, integração com a API real (4/4) e o app abrindo do cache com o servidor desligado. **Não verificado:** a tela do entregador sem rede, que precisa do login do entregador (dono), e o uso num celular.
- Para testar o build: `.claude/launch.json` tem `frontend-preview` (porta 4173; a API precisa de `DELIVERY_ALLOWED_ORIGINS` com `http://localhost:4173` e o front de `DELIVERY_API_URL` em `frontend/.env.production.local`).

## Feito em 2026-12-15 (M4, parte 2: tempo real, §17)
- Requisitos, decisões e resultado em `docs/m4-parte2-tempo-real.md`.
- WebSocket em `/api/v1/events` com `golang.org/x/net/websocket` (já era dependência; nada baixado). Avisos nascem de um gatilho na auditoria com `pg_notify` (só depois do commit) e levam só ids; a tela recarrega pela API. `resync` ao conectar e quando a escuta do banco cai; consulta periódica continua (60 s com o canal ativo).
- **Verificado:** cenários HTTP com WebSocket de verdade, mutações (origem, estabelecimento, entregador, revogação, cancelamento), binário real por 73 s e pelo proxy do Vite. **Não verificado:** a atualização na tela com login (dono).
- Correções da revisão: aviso de pedido pronto chega ao entregador (migração 00011); entregador que perde a entrega na reatribuição é avisado.
- Observado: o teste de integração da fila (`offlineQueue.e2e.test.ts`) falhou 4/4 uma vez, rodando logo depois da suíte do backend: o primeiro login passou de 5 s (hash da senha sob carga, o registro da API mostra login 200 tardio) e os outros testes ficaram sem sessão. Prazo do teste subiu para 30 s; depois disso 4/4.
- Observado: `TestRealEngineOnRoute` falhou 2 vezes rodando junto com a suíte inteira (prazo de 2 s do motor local sob carga) e passou 3/3 sozinho. Não tem relação com esta parte; fica registrado.

## Relatório de aceite do M3 (2026-12-14)

Escopo do M3 na diretriz (§26): matrizes, contrato Go/Python, VRP, validação, aplicação concorrente e replanejamento controlado (detalhes nos §15 e §16).

**Commits:** `1fd3b72`, `063e812`, `3f40fc6` (proposta e motor); `97be5d8`, `ab13b58`, `3ad77c2` (distâncias pelas ruas, D-05); `8819c41`, `c2e1716` (replanejar com entregadores na rua, D-06); `2798cf3`, `4bbd2e3` (aviso ao entregador); e o commit deste registro.

| Requisito | Estado | Evidência principal |
|---|---|---|
| Matriz pelas ruas, linha reta identificada como reserva | PASS | `TestRealOSRM` (251 pontos em ~0,5 s), `TestOSRMSpecialValues`, `TestOSRMRejectsBadReplies`, `TestSlowMatrixStillPlans`, "trecho inacessível e dado ausente não viram zero" |
| Contrato Go/Python versionado (`routing.v2`), Python recebe só o necessário | PASS | `TestRemoteSendsOnlyWhatIsNeeded`, testes de contrato em `solver/tests`, `TestChecksRejectBadProblems` |
| VRP com capacidade, prioridade, atribuídas fixas, retorno configurável | PASS | `TestHeuristicRespectsLimits`, `TestHeuristicAgainstOptimum`, `TestRealEngineAgainstReference` (OR-Tools melhor que a referência em 11 de 16 casos e nunca pior) |
| Situações distintas (viável, parcial, prazo sem solução, inválida, falha, sem entregador) | PASS | `TestPlannerDistinguishesOutcomes` |
| Não alocados visíveis com motivo | PASS | "capacidade: o que não cabe aparece com motivo", "fora da rota sem motivo", `TestRouteSnapshotExclusionsAndIsolation` |
| Validação antes de aplicar: cobertura, unicidade | PASS | "entrega repetida", "entrega faltando", "entrega de fora" |
| Validação: capacidade, tempos, distâncias, situação | PASS | "capacidade estourada", "horário mentiroso", "distância mentirosa", "situação mentirosa" |
| Validação: tenant | PASS | "outro estabelecimento não vê nem aplica" |
| Validação: estados, custódia, disponibilidade, versões | PASS | `TestRoutePlanRejectedWhenOperationChanged` (pedido cancelado, entrega coletada, atribuída à mão, entregador saiu, offline, ponto de saída mudou, entregador recebeu outra, versão velha), `TestRoutePlanCannotTransferAssigned`, `TestReplanRejectedWhenCourierMoves` |
| Aplicação atômica e concorrente | PASS | `TestConcurrentRouteApply` (5 repetições: duas propostas, atribuição manual e cancelamento ao mesmo tempo) |
| Reotimização respeita posição, custódia e progresso | PASS no escopo provisório (D-06) | `TestReplanWithCourierOnRoute`, `TestReplanKeepsFrozenStopFirst`, `TestHeuristicOnRouteStartsFromOwnPoint`, `TestRealEngineOnRoute` |
| Versão, motivo, diferenças e benefício esperado | PASS | `TestChangesAgainstCurrentRoute`, `TestHTTPRoutePlans` (motivo e diferenças nos três cálculos) |
| Aviso e confirmação do entregador | PASS | `TestHTTPRoutePlans` (aviso, confirmação, repetição, revisão antiga, rota sem mudança, rota cumprida) |
| Nenhum estabelecimento monopoliza o motor | PASS para concorrência | `TestPlannerOneRunPerTenant`, `TestPlannerGlobalLimit`, `test_busy_answers_503_and_recovers` |
| Orçamento de CPU e memória do motor Python | PASS | contêiner `delivery-solver` com 2 CPUs, 768 MiB sem swap e 64 processos; pico medido de 110 MiB nos testes do motor real; com memória apertada (100 MiB) o kernel matou um processo de cálculo, o planejamento usou a heurística e o motor voltou a responder (`TestRealEngineAgainstReference`, `TestRealEngineOnRoute` contra o contêiner) |
| Controle de frequência e de alterações desnecessárias | PASS parcial | replanejar é só manual (§8); um cálculo por estabelecimento; rota sem mudança não gera aviso; o benefício aparece antes de aplicar. Limite de ganho mínimo é decisão do dono (D-06, opção 3) |
| OpenAPI | PASS | `TestOpenAPIMatchesRoutes` e validação das respostas em `TestHTTPRoutePlans` |

**Testes de mutação** (regra removida, teste falha): conferência de versão na aplicação, filtro de rota cumprida, revisão substituída, rota sem mudança, ordem alterada, custo vigente, motivo e teto global.

**Segurança:** RLS forçado nas tabelas de rota; motor Python com token e só em 127.0.0.1; OSRM só em 127.0.0.1 e sem autenticação (aceitável só neste computador; em produção, rede interna); o motor não recebe nomes, endereços nem coordenadas: só ids, prioridades, limites e a matriz.

**Desempenho:** orçamento de 2 s com a matriz incluída; tamanho máximo (50 entregadores, 200 entregas) dentro do orçamento (`TestHeuristicMaxSizeWithinBudget`, subteste "tamanho máximo dentro do orçamento"); matriz de 251 pontos em ~0,5 s.

**Recuperação:** motor Python fora do ar → heurística própria; OSRM fora do ar → linha reta, com aviso na tela; proposta desatualizada → 409, calcula de novo.

**Riscos remanescentes:**
- Horários otimistas para quem está "a caminho" (D-06, limitação conhecida).
- Sem GPS, a partida de quem está na rua é estimada.
- Sem notificação no celular: o aviso só aparece com o app aberto.
- Testes do motor Python: 2 falhas isoladas ("1 erro") em cerca de 40 rodadas, as duas logo depois de outra carga pesada; não reproduziram sob carga simulada e o erro completo não foi capturado. Causa desconhecida; investigar se voltar.

**NOT_RUN (não é aprovação):** conferência na tela pelo dono (avisos de distância, rota de quem está na rua, faixa "Entendi", aviso no painel, motivo e diferenças); conferência local de ruas de mão única e de terra; teste com entregadores reais na rua.

**Conclusão:** M3 implementado e validado por testes. **Aceite pendente:** falta a conferência na tela pelo dono.

## Decisões técnicas registradas
- 2026-12-15: avisos em tempo real por `pg_notify` disparado na auditoria, em vez de outbox com fila. Justificativa: o aviso só diz "mudou", o dado vem da API; perda é coberta por `resync` e consulta periódica; o PostgreSQL só entrega depois do commit. Se um dia um consumidor precisar de entrega garantida (ex.: integração externa), aí entra um outbox de verdade.
- Dependências Go: pgx v5.13.0, goose v3.30.2, x/crypto v0.60.0. Roteamento HTTP previsto com `net/http` da biblioteca padrão.
- Migrations em `backend/migrations` (embutidas no binário), não em `db/migrations` como esboçado no M0.
- O módulo `deliveries` também muda o status do pedido nos passos de entrega (saiu, entregue, insucesso). Isso evita dependência circular com `orders`.
- `users` aceita INSERT de qualquer contexto (`WITH CHECK (true)`): quem controla o cadastro e o convite é o backend. Revisar no modelo de ameaças.
- Limpeza de chaves de idempotência expiradas ainda não existe (job futuro).
- Ordem de bloqueio obrigatória: entregador -> pedido -> entrega (documentada em `deliveries`). `40P01`/`40001` viram `ErrConflict` como proteção extra.
- Risco registrado para o modelo de ameaças: `users.email` é único na plataforma inteira, então convidar um e-mail que já existe em outro tenant revela que ele está cadastrado. Tratar no fluxo de convite (resposta neutra).

- Sessão: token aleatório de 32 bytes; o banco guarda só o SHA-256. Validade absoluta de 12 h; sem expiração por inatividade ainda.
- Limite de login: janela fixa de 15 min, 5 tentativas por e-mail e 20 por IP. A tentativa é contada ANTES de conferir a senha, então o teto vale com tentativas paralelas. Login bem-sucedido zera o contador do e-mail. E-mail inexistente gasta o mesmo Argon2id e devolve a mesma mensagem.
- Comando que chega com sessão revogada é recusado antes de consumir a chave de idempotência; após novo login, a mesma chave vale uma única vez.
- Risco conhecido: dois gerentes revogando a sessão um do outro ao mesmo tempo podem gerar deadlock, que vira `ErrConflict` (repetir resolve).
- Bloqueio por e-mail permite que alguém trave o login de outra pessoa por 15 min (risco aceito no M1; revisar com MFA/CAPTCHA próprio no modelo de ameaças).

## Próximo passo executável
0. Dono: conferir o M3 na tela (último item do aceite). Decidir D-06 quando quiser (em 2026-12-14 pediu para manter a política provisória) (`docs/d06-replanejamento.md`) e conferir na tela os avisos de distância (D-05) e a rota de quem está na rua. Depois: aviso e confirmação do entregador quando a rota muda (§16), e o aceite do M3.
1. Dono: conferir se as ruas e os bairros de Croatá batem com o uso local.
2. M2, parte 3b (depois de ~30 dias de uso medido): autocomplete da Geoapify como complemento da LAI (`lai.Provider`), só depois de confirmar nos termos o direito de guardar resultados, com orçamento por tenant e métricas por provedor. Agendar `purge-observations` quando houver hospedagem.
3. Convite de usuários e cadastro de membros pela API (hoje só pelo domínio/testes).
4. M4: fila offline e PWA feitas (parte 1). Dono: entrar como entregador no app instalado, registrar passos sem rede e conferir o envio quando a rede volta (único item da parte 1 ainda não visto na tela). Tempo real (§17) feito (parte 2); conferir na tela o painel atualizando sozinho. Próximas partes do M4 dependem das decisões **D-07** (financeiro, `docs/d07-financeiro.md`), **D-08** (planos e cobrança, `docs/d08-planos-assinaturas.md`) e **D-09** (rastreamento, `docs/d09-rastreamento.md`), abertas em 2026-12-16. Sem esperar a D-07 dá para fazer: recebimento registrado na entrega, caixa do entregador, ajuste/estorno e relatório do dia.
   - **Financeiro sem esperar a D-07 (pedido do dono em 2026-12-17):** parte 3a feita (recebimento na entrega, pela loja e estorno; `docs/m4-parte3-financeiro.md`). Partes 3b (caixa do entregador) e 3c (fechamento do dia, tela Financeiro, pagamentos no cartão do pedido) feitas. Tela Financeiro conferida pelo dono com login real (2026-12-18). D-07, D-08 e D-09 decididas pelo dono em 2026-12-18 (seção "Decisão do dono" em cada dossiê). Pagamento do entregador (D-07) feito em 2026-12-18 (parte 4). Assinatura do piloto (D-08) feita em 2026-12-19 (seção "Implementado" em `d08-planos-assinaturas.md`; o operador usa `cmd/billing`). Rastreamento (D-09) feito em 2026-12-19, desligado por padrão (`DELIVERY_TRACKING_ENABLED=1` só em desenvolvimento; produção depende da análise com advogado; seção "Implementado" em `d09-rastreamento.md`). Fica para depois: link do cliente para acompanhar o pedido.
