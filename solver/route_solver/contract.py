"""Contrato routing.v1: valida a entrada antes de qualquer cálculo.

Só chegam ids opacos, limites e a matriz; nada de nome, telefone, endereço ou coordenada.
"""

from dataclasses import dataclass

CONTRACT_VERSION = "routing.v1"
MAX_JOBS, MAX_COURIERS, MAX_STOPS = 200, 50, 20
MAX_VALUE = 10_000_000  # metros ou segundos por trecho
UNREACHABLE, MISSING = -1, -2


class InvalidInput(ValueError):
    pass


@dataclass(frozen=True)
class Courier:
    id: str
    profile: str
    max_stops: int


@dataclass(frozen=True)
class Job:
    id: str
    priority: int
    fixed_courier: str


@dataclass(frozen=True)
class Problem:
    run_id: str
    couriers: list[Courier]
    jobs: list[Job]
    distance: list[list[int]]  # nó 0 = origem; nó i+1 = job i
    duration: dict[str, list[list[int]]]
    service_s: int
    courier_use_s: int
    return_to_origin: bool
    budget_ms: int


def _need(ok, why):
    if not ok:
        raise InvalidInput(why)


def _obj(v, name):
    _need(isinstance(v, dict), f"{name}: esperava objeto")
    return v


def _list(v, name, size):
    _need(isinstance(v, list) and len(v) <= size, f"{name}: lista inválida")
    return v


def _int(v, name, lo, hi):
    _need(type(v) is int and lo <= v <= hi, f"{name}: inteiro fora do limite")
    return v


def _str(v, name, empty=False):
    _need(isinstance(v, str) and len(v) <= 64 and (empty or v), f"{name}: texto inválido")
    return v


def _matrix(v, name, n):
    _need(isinstance(v, list) and len(v) == n, f"{name}: tamanho inválido")
    for row in v:
        _need(isinstance(row, list) and len(row) == n, f"{name}: tamanho inválido")
        for x in row:
            _int(x, name, MISSING, MAX_VALUE)
    return v


def _unique(ids, name):
    _need(len(set(ids)) == len(ids), f"{name}: id repetido")


def parse(raw) -> Problem:
    raw = _obj(raw, "entrada")
    _need(raw.get("contract_version") == CONTRACT_VERSION, "versão de contrato desconhecida")
    couriers = []
    for c in _list(raw.get("couriers"), "couriers", MAX_COURIERS):
        c = _obj(c, "couriers")
        couriers.append(Courier(_str(c.get("id"), "courier.id"), _str(c.get("profile"), "courier.profile"),
                                _int(c.get("max_stops"), "max_stops", 1, MAX_STOPS)))
    jobs = []
    for j in _list(raw.get("jobs"), "jobs", MAX_JOBS):
        j = _obj(j, "jobs")
        jobs.append(Job(_str(j.get("delivery_id"), "job.delivery_id"), _int(j.get("priority"), "priority", 0, 100),
                        _str(j.get("fixed_courier_id"), "fixed_courier_id", empty=True)))
    _need(couriers and jobs, "sem entregador ou sem entrega")
    _unique([c.id for c in couriers], "couriers")
    _unique([j.id for j in jobs], "jobs")

    m, n = _obj(raw.get("matrix"), "matrix"), len(jobs) + 1
    distance = _matrix(m.get("distance_m"), "distance_m", n)
    durations = _obj(m.get("duration_s"), "duration_s")
    duration = {}
    for profile in {c.profile for c in couriers}:
        if profile in durations:  # perfil sem dado: o entregador fica sem rota, não vira zero
            duration[profile] = _matrix(durations[profile], "duration_s", n)

    p = _obj(raw.get("params"), "params")
    _need(type(p.get("return_to_origin")) is bool, "return_to_origin: esperava booleano")
    return Problem(
        run_id=_str(raw.get("run_id"), "run_id"), couriers=couriers, jobs=jobs, distance=distance, duration=duration,
        service_s=_int(p.get("service_s"), "service_s", 0, 86_400),
        courier_use_s=_int(p.get("courier_use_s"), "courier_use_s", 0, 86_400),
        return_to_origin=p["return_to_origin"],
        budget_ms=_int(p.get("budget_ms"), "budget_ms", 1, 30_000))
