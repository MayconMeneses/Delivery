-- M2, parte 2b: retenção dos pontos observados (LGPD, minimização).
-- Ponto pendente ou recusado com mais de 180 dias é apagado pelo comando
-- purge-observations (papel delivery_migrator). Ponto aceito fica: é a origem
-- da localização gravada no endereço.
-- A própria política limita o que pode ser apagado, mesmo que o comando erre.

-- O DELETE com filtro também exige uma política de leitura (regra do PostgreSQL),
-- então há uma de SELECT com exatamente o mesmo critério.

-- +goose Up
CREATE POLICY retention_purge ON app.address_observations
  FOR DELETE TO delivery_migrator
  USING (
    current_setting('app.retention_purge', true) = 'on'
    AND status IN ('pending', 'rejected')
    AND observed_at < now() - interval '180 days'
  );
CREATE POLICY retention_purge_read ON app.address_observations
  FOR SELECT TO delivery_migrator
  USING (
    current_setting('app.retention_purge', true) = 'on'
    AND status IN ('pending', 'rejected')
    AND observed_at < now() - interval '180 days'
  );

-- +goose Down
DROP POLICY retention_purge_read ON app.address_observations;
DROP POLICY retention_purge ON app.address_observations;
