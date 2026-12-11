"""HTTP interno: POST /v1/solve (com token) e GET /healthz.

O cálculo roda em processos separados, para uma conta pesada não travar o servidor.
Sem fila: se todos os processos estão ocupados, responde 503 e a API usa a própria heurística.
"""

import hmac
import json
import sys
import threading
from concurrent.futures import ProcessPoolExecutor
from concurrent.futures.process import BrokenProcessPool
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from . import contract

MAX_BODY = 8 * 1024 * 1024
WORKERS = 2
RESULT_MARGIN_S = 5


def _run(raw):
    from . import model  # importado no processo de cálculo

    try:
        return "ok", model.solve(contract.parse(raw))
    except contract.InvalidInput as e:
        return "invalid", str(e)


def _import():
    from . import model  # noqa: F401


class Service:
    def __init__(self, token: str):
        self._token = token.encode()
        self._slots = threading.BoundedSemaphore(WORKERS)
        self._lock = threading.Lock()
        self._pool = ProcessPoolExecutor(WORKERS, initializer=_import)

    def warm(self):
        """Carrega o OR-Tools antes do primeiro pedido (a carga leva segundos)."""
        for f in [self._pool.submit(_run, None) for _ in range(WORKERS)]:
            f.result(timeout=120)

    def close(self):
        self._pool.shutdown(wait=False, cancel_futures=True)

    def allowed(self, header: str) -> bool:
        return hmac.compare_digest(header.encode("utf-8", "replace"), b"Bearer " + self._token)

    def solve(self, raw):
        """Devolve (status HTTP, corpo)."""
        if not self._slots.acquire(blocking=False):
            return 503, {"error": "ocupado"}
        pool = self._pool
        try:
            kind, result = pool.submit(_run, raw).result(timeout=30 + RESULT_MARGIN_S)
        except BrokenProcessPool:
            self._renew(pool)
            return 500, {"error": "o cálculo falhou"}
        except Exception as e:
            print(f"erro no cálculo: {type(e).__name__}", file=sys.stderr, flush=True)
            return 500, {"error": "o cálculo falhou"}
        finally:
            self._slots.release()
        return (200, result) if kind == "ok" else (422, {"error": result})

    def _renew(self, broken):
        with self._lock:
            if self._pool is broken:
                self._pool = ProcessPoolExecutor(WORKERS, initializer=_import)


class _Handler(BaseHTTPRequestHandler):
    timeout = 10
    service: Service

    def _send(self, status, body):
        data = json.dumps(body).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        self._send(*((200, {"status": "ok"}) if self.path == "/healthz" else (404, {"error": "não encontrado"})))

    def do_POST(self):
        self.close_connection = True
        if not self.service.allowed(self.headers.get("Authorization", "")):
            return self._send(401, {"error": "não autorizado"})
        if self.path != "/v1/solve":
            return self._send(404, {"error": "não encontrado"})
        size = self.headers.get("Content-Length", "")
        if not (size.isascii() and size.isdigit()) or int(size) > MAX_BODY:
            return self._send(413, {"error": "tamanho inválido"})
        try:
            raw = json.loads(self.rfile.read(int(size)))
        except (ValueError, RecursionError):
            return self._send(400, {"error": "JSON inválido"})
        self._send(*self.service.solve(raw))

    def log_message(self, *args):
        pass  # sem log por pedido: a API já registra


def make_server(service: Service, host: str, port: int) -> ThreadingHTTPServer:
    handler = type("Handler", (_Handler,), {"service": service})
    server = ThreadingHTTPServer((host, port), handler)
    server.daemon_threads = True
    return server
