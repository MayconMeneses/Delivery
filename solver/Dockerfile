# Motor de rotas (OR-Tools). Serviço interno: só a API fala com ele, com token.
# Base fixada por digest; dependências conferidas por hash (requirements.lock).
FROM python@sha256:03d49e06b761277805c529646a538515c22d7b1e2240fc62b704b0e027a2ae2e

ENV PYTHONDONTWRITEBYTECODE=1 \
    PYTHONUNBUFFERED=1 \
    PIP_DISABLE_PIP_VERSION_CHECK=1 \
    PIP_NO_CACHE_DIR=1

WORKDIR /app
COPY requirements.lock .
RUN pip install --require-hashes --only-binary :all: -r requirements.lock
COPY route_solver ./route_solver

# Sem root. No contêiner escuta em todas as interfaces dele; quem limita o acesso é o
# mapeamento de porta do compose (só 127.0.0.1 neste computador).
USER 65534:65534
ENV DELIVERY_SOLVER_HOST=0.0.0.0 \
    DELIVERY_SOLVER_PORT=8091
EXPOSE 8091
CMD ["python", "-m", "route_solver"]
