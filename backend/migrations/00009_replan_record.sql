-- M3: cada replanejamento registra motivo e diferenças (diretriz §16: "versione reotimizações
-- e registre motivo, diferenças e benefício esperado"). As diferenças são calculadas junto com
-- a proposta, porque a matriz de distâncias não é guardada.

-- +goose Up
ALTER TABLE app.route_plans
  ADD COLUMN reason text NOT NULL DEFAULT 'replanejamento manual' CHECK (char_length(reason) BETWEEN 1 AND 200),
  ADD COLUMN changes jsonb NOT NULL DEFAULT '[]';

-- +goose Down
ALTER TABLE app.route_plans DROP COLUMN reason, DROP COLUMN changes;
