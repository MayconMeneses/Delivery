-- Perfil de rotas do Delivery: o de carro do OSRM, mais as estradas de terra.
-- O perfil padrão ignora highway=track, que é boa parte das vias rurais de Croatá.
local car = require('car')
local original = car.setup

car.setup = function()
  local profile = original()
  profile.speeds.highway.track = 15 -- km/h, provisório: calibrar com entregas reais
  return profile
end

return car
