-- M3: confirmação do entregador quando a rota dele muda (diretriz §16: "comunique a nova
-- versão ao entregador e trate confirmação pendente"). NULL = ainda não confirmou.
-- Rotas gravadas antes desta migração também ficam pendentes: ninguém avisou o entregador.

-- +goose Up
ALTER TABLE app.routes
  ADD COLUMN acknowledged_at timestamptz,
  ADD CONSTRAINT routes_ack_after_creation CHECK (acknowledged_at IS NULL OR acknowledged_at >= created_at);

-- +goose Down
ALTER TABLE app.routes DROP CONSTRAINT routes_ack_after_creation, DROP COLUMN acknowledged_at;
