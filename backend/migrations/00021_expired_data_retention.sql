-- D-15: prazo dos dados temporários (LGPD, minimização). Apagados pelo serviço de limpeza diária
-- (cmd/cleanup, papel delivery_migrator). Mesmo padrão da 00005: a própria política limita o que pode
-- sair, mesmo que o comando erre, e o DELETE com filtro exige também uma política de leitura igual.
--   * sessions: 6 meses depois do vencimento (Marco Civil da Internet, art. 15: mínimo de 6 meses);
--   * idempotency_keys: ao vencer (24 h);
--   * order_links e access_links: 30 dias depois do vencimento;
--   * login_throttle: 1 dia sem uso (a janela do limite é de 15 min).
-- Os mesmos prazos estão em internal/retention; mudar um exige mudar o outro.

-- +goose Up
CREATE POLICY expired_purge ON app.sessions FOR DELETE TO delivery_migrator
  USING (current_setting('app.expired_purge', true) = 'on' AND expires_at < now() - interval '6 months');
CREATE POLICY expired_purge_read ON app.sessions FOR SELECT TO delivery_migrator
  USING (current_setting('app.expired_purge', true) = 'on' AND expires_at < now() - interval '6 months');

CREATE POLICY expired_purge ON app.idempotency_keys FOR DELETE TO delivery_migrator
  USING (current_setting('app.expired_purge', true) = 'on' AND expires_at < now());
CREATE POLICY expired_purge_read ON app.idempotency_keys FOR SELECT TO delivery_migrator
  USING (current_setting('app.expired_purge', true) = 'on' AND expires_at < now());

CREATE POLICY expired_purge ON app.order_links FOR DELETE TO delivery_migrator
  USING (current_setting('app.expired_purge', true) = 'on' AND expires_at < now() - interval '30 days');
CREATE POLICY expired_purge_read ON app.order_links FOR SELECT TO delivery_migrator
  USING (current_setting('app.expired_purge', true) = 'on' AND expires_at < now() - interval '30 days');

CREATE POLICY expired_purge ON app.access_links FOR DELETE TO delivery_migrator
  USING (current_setting('app.expired_purge', true) = 'on' AND expires_at < now() - interval '30 days');
CREATE POLICY expired_purge_read ON app.access_links FOR SELECT TO delivery_migrator
  USING (current_setting('app.expired_purge', true) = 'on' AND expires_at < now() - interval '30 days');

CREATE POLICY expired_purge ON app.login_throttle FOR DELETE TO delivery_migrator
  USING (current_setting('app.expired_purge', true) = 'on' AND window_start < now() - interval '1 day');
CREATE POLICY expired_purge_read ON app.login_throttle FOR SELECT TO delivery_migrator
  USING (current_setting('app.expired_purge', true) = 'on' AND window_start < now() - interval '1 day');

-- +goose Down
DROP POLICY expired_purge_read ON app.login_throttle;
DROP POLICY expired_purge ON app.login_throttle;
DROP POLICY expired_purge_read ON app.access_links;
DROP POLICY expired_purge ON app.access_links;
DROP POLICY expired_purge_read ON app.order_links;
DROP POLICY expired_purge ON app.order_links;
DROP POLICY expired_purge_read ON app.idempotency_keys;
DROP POLICY expired_purge ON app.idempotency_keys;
DROP POLICY expired_purge_read ON app.sessions;
DROP POLICY expired_purge ON app.sessions;
