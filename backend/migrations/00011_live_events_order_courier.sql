-- Avisos de pedido também chegam ao entregador da entrega (ex.: "pedido pronto, pode coletar").
-- O registro do pedido não tem o entregador; ele vem da entrega do pedido, na mesma transação.

-- +goose Up
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app.notify_live_event() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  couriers text[];
  order_courier text;
BEGIN
  IF NEW.entity NOT IN ('order', 'delivery', 'courier', 'route', 'route_plan', 'customer',
                        'customer_address', 'address_observation') THEN
    RETURN NULL;
  END IF;
  IF NEW.entity = 'order' AND NEW.entity_id IS NOT NULL THEN
    SELECT courier_id::text INTO order_courier FROM app.deliveries WHERE order_id = NEW.entity_id;
  END IF;
  SELECT coalesce(array_agg(DISTINCT c), '{}') INTO couriers
    FROM unnest(ARRAY[NEW.before ->> 'courier_id', NEW.after ->> 'courier_id', order_courier]) AS c
   WHERE c IS NOT NULL;
  PERFORM pg_notify('delivery_events', json_build_object(
    'v', 1, 'id', NEW.id, 'tenant', NEW.tenant_id, 'type', NEW.action, 'entity', NEW.entity,
    'entity_id', NEW.entity_id, 'couriers', couriers, 'at', NEW.at)::text);
  RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION app.notify_live_event() RETURNS trigger LANGUAGE plpgsql AS $$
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
