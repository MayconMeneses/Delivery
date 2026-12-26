# Delivery: plataforma de gestão operacional

SaaS multi-tenant para estabelecimentos gerirem pedidos, entregadores e entregas.
Decisões de produto: pasta [docs](docs).

## Rodar localmente (desenvolvimento)

Pré-requisitos: Go 1.27+ e Docker Desktop.

```powershell
docker compose -f deploy/docker-compose.yml up -d
```

```powershell
cd backend; $env:DELIVERY_REQUIRE_DB="1"; go test -count=1 ./...
```

Os testes aplicam as migrations no banco `delivery_test` com o papel `delivery_migrator` e executam os cenários com o papel `delivery_app` (sem superusuário e sem `BYPASSRLS`). As senhas de `deploy/` são fictícias e servem só para desenvolvimento.

## Estrutura

```
backend/            Go (monólito modular)
  cmd/migrate       aplica migrations
  migrations/       SQL versionado (goose), embutido no binário
  internal/         tenancy, access, customers, orders, couriers, deliveries, routing, audit, idempotency
solver/             serviço interno de rotas (Python, OR-Tools)
deploy/             docker-compose de desenvolvimento (PostGIS)
docs/               decisões de produto e notas técnicas
```

## Subir a API localmente

```powershell
cd backend
$env:DELIVERY_APP_DSN="postgres://delivery_app:dev_app_pw@localhost:5433/delivery?sslmode=disable"
go run ./cmd/migrate   # usa DELIVERY_MIGRATOR_DSN
go run ./cmd/api       # escuta em 127.0.0.1:8080; contrato em /api/v1/openapi.yaml
```

Variáveis: `DELIVERY_ADDR`, `DELIVERY_COOKIE_SECURE=1` (obrigatório fora de localhost), `DELIVERY_COOKIE_NAME`, `DELIVERY_ALLOWED_ORIGINS`.

## Motor de rotas (opcional)

Sem ele, a API calcula rotas com a heurística própria.

**Em contêiner (recomendado):** limites de 2 CPUs, 768 MiB e 64 processos, só leitura e sem root.
Crie `deploy/dev-solver.local.env` (fora do git) com `DELIVERY_SOLVER_TOKEN=<segredo de 32+ caracteres>` e:

```powershell
docker compose -f deploy/docker-compose.yml --profile rotas up -d --build solver   # 127.0.0.1:8091
```

**Direto no Python 3.13 ou 3.14** (necessário para os testes do motor):

```powershell
cd solver
python -m venv .venv
.venv\Scripts\python -m pip install --require-hashes --only-binary :all: -r requirements.lock
.venv\Scripts\python -m unittest      # testes
$env:DELIVERY_SOLVER_TOKEN="<segredo de 32+ caracteres>"
.venv\Scripts\python -m route_solver  # 127.0.0.1:8091
```

Na API, defina `DELIVERY_SOLVER_URL=http://127.0.0.1:8091` e o mesmo `DELIVERY_SOLVER_TOKEN`.
Os testes do Go sobem o motor pelo `.venv`; para testá-los contra um motor já no ar (o contêiner),
defina `DELIVERY_TEST_SOLVER_URL` e `DELIVERY_SOLVER_TOKEN`.

## Distâncias pelas ruas (opcional)

Sem elas, as rotas usam estimativas em linha reta (a tela avisa). Com o OSRM próprio:

```powershell
.\deploy\osrm\preparar-mapa.ps1   # baixa as vias de Croatá e arredores (Overpass) e prepara o mapa
docker compose -f deploy/docker-compose.yml --profile rotas up -d osrm   # 127.0.0.1:5001
```

Na API, defina `DELIVERY_OSRM_URL=http://127.0.0.1:5001`. Para atualizar o mapa, rode o script de novo e recrie o serviço (`up -d --force-recreate osrm`). Outra região: parâmetro `-Area sul,oeste,norte,leste`. Não use o mapa de um estado ou região inteira numa máquina com pouca memória: o do Nordeste travou o Docker com 3,75 GB. Dados © contribuidores do OpenStreetMap (ODbL).

## Ambiente de demonstração completo (API + telas)

```powershell
# 1) banco e migrations (ver acima); 2) dados fictícios — escolha uma senha local de 10+ caracteres
cd backend
$env:DELIVERY_APP_DSN="postgres://delivery_app:dev_app_pw@localhost:5433/delivery?sslmode=disable"
$env:DELIVERY_SEED_PASSWORD="<sua-senha-local>"
go run ./cmd/seed
# base de endereços FICTÍCIA ("Cidade Demonstração") para a busca de endereço
$env:DELIVERY_MIGRATOR_DSN="postgres://delivery_migrator:dev_migrator_pw@localhost:5433/delivery?sslmode=disable"
go run ./cmd/seed-lai
# base OFICIAL da região inicial (Croatá-CE, IBGE: distritos, bairros, comunidades e ruas)
go run ./cmd/load-lai
# retenção LGPD: apaga pontos da porta pendentes/recusados com mais de 180 dias, o trajeto dos entregadores com
# mais de 30 dias e os dados temporários vencidos (docs/d15-prazo-dados-temporarios.md; em produção, o serviço cleanup faz isso todo dia; aqui, quando quiser)
go run ./cmd/cleanup
# assinatura (operador da plataforma, nunca o estabelecimento): situação e uso do mês, "pago até", preço
go run ./cmd/billing status
go run ./cmd/billing pay -tenant <id> -until 2027-01-31 -receipt "<id do Pix>" -by "<seu nome>"
go run ./cmd/billing price -amount 99,90 -by "<seu nome>"
# teste de carga (M5): só aceita uma base delivery_load* e uma API ligada a ela
go run ./cmd/loadtest -api http://127.0.0.1:8093 -tenants 5 -couriers 9 -orders-per-hour 180 -duration 10m
# 3) API aceitando o painel local
$env:DELIVERY_ALLOWED_ORIGINS="http://localhost:5173"
# posição do entregador (D-09): desligada por padrão; ligar só em desenvolvimento, com dados de teste
$env:DELIVERY_TRACKING_ENABLED="1"
go run ./cmd/api
# 4) em outro terminal
cd frontend; npm install; npm run dev   # http://localhost:5173
# mapa (opcional): copie frontend/.env.example para frontend/.env.local e coloque a chave da Geoapify
```

Usuários do seed: `dono@demo.invalid` (painel) e `entregador@demo.invalid` (tela do entregador), ambos com a senha escolhida.

O resto da equipe é cadastrado na tela **Equipe** (dono ou gerente), que gera um link de uso único para a pessoa escolher a senha. Se o proprietário esquecer a dele: `go run ./cmd/tenant reset-owner -login <e-mail ou celular>`, com a senha nova em `DELIVERY_OWNER_PASSWORD`. Detalhes em `docs/d14-login-da-equipe.md`.
Testes do frontend: `npm test`; checagem de tipos: `npm run typecheck`.

## Imagens de produção

```powershell
pwsh -File deploy/prod/build.ps1   # monta as imagens e mostra as etiquetas (recusa alterações não commitadas)
# ensaio da pilha: HTTPS com certificado próprio, painel, API, backup e travas
pwsh -File deploy/prod/smoke.ps1 -Image delivery-api:<versão> -WebImage delivery-web:<versão> -DbImage delivery-db:<versão>
# ensaio de desastre: mata o banco, apaga os dados e restaura do backup criptografado
pwsh -File deploy/prod/backup-drill.ps1 -Image delivery-api:<versão> -WebImage delivery-web:<versão> -DbImage delivery-db:<versão>
```

Fora de localhost a API não sobe com configuração insegura: cookie sem `Secure`/`__Host-`, origem sem `https://` ou senha de desenvolvimento no banco.
