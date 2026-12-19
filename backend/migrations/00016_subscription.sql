-- D-08 (decisão do dono, 2026-12-18): um plano só no piloto, cobrança manual fora do
-- sistema, teste grátis de 30 dias, carência de 7 dias e, depois dela, só CRIAR PEDIDO NOVO
-- fica bloqueado. O que está em andamento termina; consulta e exportação continuam.
--
-- Quem grava "pago até" é o operador da plataforma, pelo comando cmd/billing (papel
-- delivery_migrator). O papel da aplicação só LÊ: nenhum usuário de estabelecimento, nem
-- o dono, consegue estender a própria assinatura, mesmo com defeito no código.
--
-- Datas são do calendário do estabelecimento (tenants.timezone): "pago até 10/01" vale o
-- dia 10 inteiro; carência de 11 a 17; pedido novo bloqueado a partir da meia-noite do 18.
-- O teste grátis segue a mesma regra (30 dias + 7 de carência).

-- +goose Up
-- Fim do teste grátis. Estabelecimentos que já existem ganham 30 dias a partir de agora
-- (não da criação), para ninguém ser bloqueado pela própria migração.
ALTER TABLE app.tenants ADD COLUMN trial_until date NOT NULL
  DEFAULT ((now() AT TIME ZONE 'America/Sao_Paulo')::date + 30);

-- Estabelecimento novo: 30 dias contados no fuso dele, sempre pelo servidor.
-- +goose StatementBegin
CREATE FUNCTION app.tenant_trial() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  NEW.trial_until := (now() AT TIME ZONE NEW.timezone)::date + 30;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER tenant_trial BEFORE INSERT ON app.tenants FOR EACH ROW EXECUTE FUNCTION app.tenant_trial();

-- "Pago até": livro só de inclusão. Vale o registro MAIS RECENTE (assim um erro de
-- digitação se corrige com um registro novo, que também fica na história).
CREATE TABLE app.subscription_payments (
  tenant_id    uuid NOT NULL DEFAULT app.current_tenant() REFERENCES app.tenants (id),
  id           uuid NOT NULL DEFAULT gen_random_uuid(),
  paid_until   date NOT NULL CHECK (paid_until BETWEEN '2026-01-01' AND '2100-12-31'),
  amount_cents bigint CHECK (amount_cents IS NULL OR amount_cents BETWEEN 0 AND 100000000),
  receipt_ref  text NOT NULL CHECK (length(btrim(receipt_ref)) BETWEEN 1 AND 200), -- comprovante (referência)
  recorded_by  text NOT NULL CHECK (length(btrim(recorded_by)) BETWEEN 1 AND 100), -- operador
  recorded_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, id),
  UNIQUE (id)
);
CREATE INDEX subscription_payments_latest ON app.subscription_payments (tenant_id, recorded_at DESC, id DESC);
ALTER TABLE app.subscription_payments ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.subscription_payments FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON app.subscription_payments
  USING (tenant_id = app.current_tenant()) WITH CHECK (tenant_id = app.current_tenant());
GRANT SELECT ON app.subscription_payments TO delivery_app;

-- Preço do plano único, com vigência (mudar o preço não muda o que já foi cobrado).
-- Tabela da plataforma, sem tenant: o operador grava, a aplicação lê.
CREATE TABLE app.plan_prices (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  price_cents    bigint NOT NULL CHECK (price_cents BETWEEN 0 AND 100000000),
  effective_from timestamptz NOT NULL DEFAULT now(),
  recorded_by    text NOT NULL CHECK (length(btrim(recorded_by)) BETWEEN 1 AND 100)
);
-- +goose StatementBegin
CREATE FUNCTION app.plan_price_now() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  NEW.effective_from := now();
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER plan_price_now BEFORE INSERT ON app.plan_prices FOR EACH ROW EXECUTE FUNCTION app.plan_price_now();
-- Como nas tabelas globais da LAI: todos leem; só o operador grava, e só com a marca ligada.
ALTER TABLE app.plan_prices ENABLE ROW LEVEL SECURITY;
ALTER TABLE app.plan_prices FORCE ROW LEVEL SECURITY;
CREATE POLICY plan_price_read ON app.plan_prices FOR SELECT USING (true);
CREATE POLICY plan_price_set ON app.plan_prices FOR INSERT TO delivery_migrator
  WITH CHECK (current_setting('app.platform_operator', true) = 'on');
GRANT SELECT ON app.plan_prices TO delivery_app;

-- O operador lista os estabelecimentos (só leitura, só com a marca ligada na transação).
CREATE POLICY platform_operator_read ON app.tenants FOR SELECT TO delivery_migrator
  USING (current_setting('app.platform_operator', true) = 'on');

-- Situação do estabelecimento corrente, calculada na hora (nunca guardada).
-- +goose StatementBegin
CREATE FUNCTION app.subscription_state(
  OUT status text, OUT paid boolean, OUT covered_until date, OUT grace_until date, OUT today date
) LANGUAGE sql STABLE AS $$
  WITH t AS (SELECT timezone, trial_until FROM app.tenants WHERE id = app.current_tenant()),
       p AS (SELECT paid_until FROM app.subscription_payments
              WHERE tenant_id = app.current_tenant() ORDER BY recorded_at DESC, id DESC LIMIT 1),
       c AS (SELECT (now() AT TIME ZONE t.timezone)::date AS today,
                    (SELECT paid_until FROM p) IS NOT NULL AS paid,
                    coalesce((SELECT paid_until FROM p), t.trial_until) AS covered
               FROM t)
  SELECT CASE WHEN today <= covered THEN CASE WHEN paid THEN 'active' ELSE 'trial' END
              WHEN today <= covered + 7 THEN 'grace'
              ELSE 'blocked' END,
         paid, covered, covered + 7, today
    FROM c
$$;
-- +goose StatementEnd

-- Bloqueio: só a criação de pedido. Fica no banco para valer em qualquer caminho.
-- +goose StatementBegin
CREATE FUNCTION app.orders_require_subscription() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF (SELECT status FROM app.subscription_state()) = 'blocked' THEN
    RAISE EXCEPTION 'assinatura vencida: pedido novo bloqueado' USING ERRCODE = 'DL402';
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER orders_require_subscription BEFORE INSERT ON app.orders
  FOR EACH ROW EXECUTE FUNCTION app.orders_require_subscription();

-- +goose Down
DROP TRIGGER orders_require_subscription ON app.orders;
DROP FUNCTION app.orders_require_subscription();
DROP FUNCTION app.subscription_state();
DROP POLICY platform_operator_read ON app.tenants;
DROP TABLE app.plan_prices;
DROP FUNCTION app.plan_price_now();
DROP TABLE app.subscription_payments;
DROP TRIGGER tenant_trial ON app.tenants;
DROP FUNCTION app.tenant_trial();
ALTER TABLE app.tenants DROP COLUMN trial_until;
