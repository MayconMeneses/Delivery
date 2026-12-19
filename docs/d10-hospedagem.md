# D-10 — Hospedagem e orçamento mensal

Aberta em 2026-12-19 (M5). **Situação:** o dono decidiu deixar para depois (2026-12-19); RPO 15 min / RTO 4 h aprovados. Precisa ser decidida antes da homologação final (M0) porque define: onde fica o backup, a criptografia, o RPO real e o hardware em que a carga é medida.

## O que precisa rodar
API Go, banco PostgreSQL + PostGIS, serviço de rotas em Python (solver) e OSRM com o mapa de Croatá. Hoje tudo roda em Docker numa máquina virtual de 3,75 GB nesta máquina, com folga. Para o piloto: **4 GB de RAM e 2 a 4 vCPU** bastam (a confirmar no teste de carga).

Exigências da diretriz (§21, §22): backup **criptografado**, **fora** da máquina do banco, com restauração testada em ambiente separado; RPO e RTO medidos; ambientes separados; segredos fora do código.

## Opções (preços pesquisados em 2026-12-19, em fontes de terceiros; confirmar no site oficial antes de contratar)

| Opção | Como fica | Custo aproximado/mês | Prós | Contras |
|---|---|---|---|---|
| **A) Servidor virtual em São Paulo + backup em outro provedor** (recomendado) | Tudo no mesmo servidor em Docker; cópia contínua do banco (WAL) criptografada para armazenamento de objetos de outra empresa | servidor 4 GB: ~US$ 24 (AWS Lightsail SP) ou R$ 33–99 (provedores nacionais); armazenamento do backup: centavos a poucos reais | perto de Croatá (menos atraso no celular); barato; RPO de 15 min possível com arquivamento contínuo | nós cuidamos do banco (atualização, monitoramento); a ferramenta de arquivamento contínuo é um download a aprovar |
| **B) Servidor + banco gerenciado** | API, solver e OSRM no servidor; banco num serviço gerenciado com recuperação a um ponto no tempo | servidor + ~US$ 15 do banco (DigitalOcean, 1 GB, 7 dias de recuperação) | backup e recuperação prontos | o DigitalOcean não tem região no Brasil (mais atraso); PostGIS na lista dele não confirmado em fonte oficial; regras de plano mudaram em out–nov/2026 |
| **C) Servidor na Europa (Hetzner)** | igual à A, na Alemanha ou Finlândia | ~€ 36 (CPX32, 4 vCPU, 8 GB) | muita máquina pelo preço | longe do Brasil; preços subiram em 2026 e planos antigos saíram de venda |

Orçamento estimado da opção A: **US$ 25 a 35 por mês** (ou R$ 40 a 110 com provedor nacional), sem contar domínio.

## Recomendação
Opção **A** no piloto: servidor de 4 GB em São Paulo e backup criptografado em outro provedor. É o mais barato que cumpre o §21 e fica perto dos entregadores. Revisar quando houver vários estabelecimentos.

Nada é contratado sem o dono: criar conta, informar pagamento e aceitar termos ficam com ele.

## Fontes (terceiros, consultadas em 2026-12-19)
- Hetzner: betterstack.com/community/guides/web-servers/hetzner-cloud-review/, costsignal.org/blog/hetzner-price-increase-2026-alternatives
- DigitalOcean: gregale.dev/articles/managed-postgres-pricing-compared, infratally.com/articles/digitalocean-managed-postgres-deep-dive/
- Brasil: serverspace.com.br/about/blog/melhores-vps-brasil-2026/, king.host/servidor-vps, ssdnodes.com/learn/lang/pt/amazon-vps-in-sao-paulo-what-lightsail-costs
