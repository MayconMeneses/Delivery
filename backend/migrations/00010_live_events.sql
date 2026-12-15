-- Avisos em tempo real (§17): cada registro de auditoria da operação vira um aviso no canal
-- 'delivery_events'. pg_notify só entrega se a transação confirmar; comando desfeito não avisa.
-- O aviso leva só ids: a tela busca os dados pela API, com as permissões de sempre.

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION app.notify_live_event() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  couriers text[];
BEGIN
  IF NEW.entity NOT IN ('order', 'delivery', 'courier', 'route', 'route_plan', 'customer',
                        'customer_address', 'address_observation') THEN
    RETURN NULL;
  END IF;
  SELECT coalesce(array_agg(DISTINCT c), '{}') INTO couriers
    FROM unnest(ARRAY[NEW.before ->> 'courier_id', NEW.after ->> 'courier_id']) AS c
   WHERE c IS NOT NULL;
  PERFORM pg_notify('delivery_events', json_build_object(
    'v', 1, 'id', NEW.id, 'tenant', NEW.tenant_id, 'type', NEW.action, 'entity', NEW.entity,
    'entity_id', NEW.entity_id, 'couriers', couriers, 'at', NEW.at)::text);
  RETURN NULL;
END
$$;
-- +goose StatementEnd

CREATE TRIGGER audit_log_live_event AFTER INSERT ON app.audit_log
  FOR EACH ROW EXECUTE FUNCTION app.notify_live_event();
GRANT EXECUTE ON FUNCTION app.notify_live_event() TO delivery_app;

-- +goose Down
DROP TRIGGER audit_log_live_event ON app.audit_log;
DROP FUNCTION app.notify_live_event();
