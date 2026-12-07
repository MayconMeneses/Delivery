-- M2, parte 2c: erro observado (seção 13, "meça ... erros observados").
-- Na revisão, guarda a distância entre a localização que o endereço tinha e o ponto
-- da porta. Depois de aceitar, a localização antiga é sobrescrita, então a distância
-- só pode ser medida nesse momento. NULL = o endereço não tinha localização.

-- +goose Up
ALTER TABLE app.address_observations
  ADD COLUMN prev_distance_m real CHECK (prev_distance_m IS NULL OR prev_distance_m >= 0);

-- +goose Down
ALTER TABLE app.address_observations DROP COLUMN prev_distance_m;
