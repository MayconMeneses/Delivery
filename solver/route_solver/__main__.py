"""Sobe o serviço de rotas: python -m route_solver

  DELIVERY_SOLVER_TOKEN  segredo compartilhado com a API (obrigatório, 32+ caracteres)
  DELIVERY_SOLVER_HOST   padrão 127.0.0.1 (serviço interno; nunca expor à internet)
  DELIVERY_SOLVER_PORT   padrão 8091
"""

import os
import sys

from .server import Service, make_server


def main():
    token = os.environ.get("DELIVERY_SOLVER_TOKEN", "")
    if len(token) < 32:
        sys.exit("defina DELIVERY_SOLVER_TOKEN com 32 caracteres ou mais")
    host = os.environ.get("DELIVERY_SOLVER_HOST", "127.0.0.1")
    port = int(os.environ.get("DELIVERY_SOLVER_PORT", "8091"))
    service = Service(token)
    service.warm()
    server = make_server(service, host, port)
    print(f"motor de rotas ouvindo em {server.server_address[0]}:{server.server_address[1]}", flush=True)
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        pass
    finally:
        service.close()


if __name__ == "__main__":
    main()
