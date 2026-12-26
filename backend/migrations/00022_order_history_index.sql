-- Histórico de pedidos: período e páginas pela ordem de criação, do mais novo ao mais antigo.
-- O índice de 00001 começa pela situação e não serve para essa ordem.

-- +goose Up
CREATE INDEX orders_history_idx ON app.orders (tenant_id, created_at DESC, id DESC);

-- +goose Down
DROP INDEX app.orders_history_idx;
