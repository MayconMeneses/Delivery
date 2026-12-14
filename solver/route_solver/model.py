"""Modelo de rotas no OR-Tools, com o MESMO custo do backend (evaluate, em check.go):

  soma da chegada de cada parada × (1 + prioridade)
  + courier_use_s por entregador acionado
  + o tempo de retorno, quando configurado.

Restrições obrigatórias: limite de paradas, entregador já atribuído, trechos sem caminho.
Quem já está na rua parte do próprio nó (start_node) e não paga o acionamento.
O prazo esgotado não prova inviabilidade nem ótimo: o resultado é só "viável" ou "parcial".
"""

import time

from ortools import __version__ as ORTOOLS_VERSION
from ortools.constraint_solver import pywrapcp, routing_enums_pb2

from .contract import CONTRACT_VERSION, Problem

ENGINE = "or-tools-routing"
DROP_PENALTY = 10**10  # deixar de fora custa mais que qualquer rota possível
HORIZON = 10**8
FORBIDDEN = HORIZON + 1  # trecho sem caminho ou sem dado estoura o horizonte


def limit_ms(p: Problem) -> int:
    """Tempo de busca: cresce com o problema, sem passar do orçamento recebido."""
    return max(50, min(p.budget_ms, 200 + 20 * len(p.jobs)))


def _usable(p: Problem, dur, i, j):
    return dur is not None and p.distance[i][j] >= 0 and dur[i][j] >= 0


def _travel(p: Problem, courier, i, j):
    """Tempo do trecho; None se não dá para usar."""
    dur = p.duration.get(courier.profile)
    return dur[i][j] if _usable(p, dur, i, j) else None


def _is_job(p: Problem, node):
    return 1 <= node <= len(p.jobs)


def _time_matrix(p: Problem, courier):
    n = len(p.distance)
    out = [[0] * n for _ in range(n)]
    for i in range(n):
        for j in range(n):
            if i == j or (j == 0 and not p.return_to_origin):
                continue
            if j > len(p.jobs):  # ponto de partida: nunca é destino
                out[i][j] = FORBIDDEN
                continue
            t = _travel(p, courier, i, j)
            out[i][j] = FORBIDDEN if t is None else t + (p.service_s if _is_job(p, i) else 0)
    return out


def solve(p: Problem) -> dict:
    started = time.monotonic()
    n, vehicles = len(p.distance), len(p.couriers)
    starts = [c.start_node for c in p.couriers]
    manager = pywrapcp.RoutingIndexManager(n, vehicles, starts, [0] * vehicles)
    routing = pywrapcp.RoutingModel(manager)

    matrices, times, backs = {}, [], []
    for c in p.couriers:
        if c.profile not in matrices:
            m = _time_matrix(p, c)
            back = [[(p.duration[c.profile][i][0] if j == 0 and _is_job(p, i) and m[i][0] < HORIZON else 0)
                     if p.return_to_origin else 0
                     for j in range(n)] for i in range(n)]
            matrices[c.profile] = (routing.RegisterTransitMatrix(m), routing.RegisterTransitMatrix(back))
        times.append(matrices[c.profile][0])
        backs.append(matrices[c.profile][1])

    routing.AddDimensionWithVehicleTransits(times, 0, HORIZON, True, "time")
    clock = routing.GetDimensionOrDie("time")
    ones = routing.RegisterUnaryTransitVector([1 if _is_job(p, i) else 0 for i in range(n)])
    routing.AddDimensionWithVehicleCapacity(ones, 0, [c.max_stops for c in p.couriers], True, "stops")

    vehicle_of = {c.id: v for v, c in enumerate(p.couriers)}
    free = [-1] + [v for v, c in enumerate(p.couriers) if not c.on_route]  # quem está na rua não recebe pedido novo
    for v in range(vehicles):
        routing.SetArcCostEvaluatorOfVehicle(backs[v], v)
        routing.SetFixedCostOfVehicle(0 if p.couriers[v].on_route else p.courier_use_s, v)
    for k, job in enumerate(p.jobs):
        idx = manager.NodeToIndex(k + 1)
        routing.AddDisjunction([idx], DROP_PENALTY * (1 + job.priority))
        clock.SetCumulVarSoftUpperBound(idx, 0, 1 + job.priority)
        if job.fixed_courier:
            v = vehicle_of.get(job.fixed_courier)
            routing.VehicleVar(idx).SetValues([-1] if v is None else [-1, v])
        elif len(free) < vehicles + 1:
            routing.VehicleVar(idx).SetValues(free)

    params = pywrapcp.DefaultRoutingSearchParameters()
    params.first_solution_strategy = routing_enums_pb2.FirstSolutionStrategy.PARALLEL_CHEAPEST_INSERTION
    params.local_search_metaheuristic = routing_enums_pb2.LocalSearchMetaheuristic.GUIDED_LOCAL_SEARCH
    params.time_limit.FromMilliseconds(limit_ms(p))
    found = routing.SolveWithParameters(params)

    out = {"contract_version": CONTRACT_VERSION, "run_id": p.run_id, "engine": ENGINE,
           "engine_version": ORTOOLS_VERSION, "routes": [], "unallocated": [], "status": "timeout_no_solution",
           "metrics": {"elapsed_ms": 0}}
    if found is None:
        out["unallocated"] = [{"delivery_id": j.id, "reason": "not_calculated"} for j in p.jobs]
    else:
        _extract(p, manager, routing, found, out)
    elapsed = int((time.monotonic() - started) * 1000)
    # A busca local só para pelo tempo; "atingiu o limite" não quer dizer que faltou solução.
    out["metrics"] = {"elapsed_ms": elapsed, "time_limit_hit": elapsed >= limit_ms(p)}
    return out


def _extract(p: Problem, manager, routing, found, out):
    count = [0] * len(p.couriers)
    done = set()
    for v, c in enumerate(p.couriers):
        node, now, meters, stops = c.start_node, 0, 0, []
        idx = found.Value(routing.NextVar(routing.Start(v)))
        while not routing.IsEnd(idx):
            nxt = manager.IndexToNode(idx)
            leg = p.distance[node][nxt]
            now += p.duration[c.profile][node][nxt]
            meters += leg
            stops.append({"delivery_id": p.jobs[nxt - 1].id, "leg_m": leg, "arrival_s": now})
            done.add(nxt)
            now += p.service_s
            node = nxt
            idx = found.Value(routing.NextVar(idx))
        if not stops:
            continue
        if p.return_to_origin:
            now += p.duration[c.profile][node][0]
            meters += p.distance[node][0]
        count[v] = len(stops)
        out["routes"].append({"courier_id": c.id, "stops": stops, "distance_m": meters, "duration_s": now})
    for k, job in enumerate(p.jobs):
        if k + 1 not in done:
            free = any(count[v] < c.max_stops for v, c in enumerate(p.couriers)
                       if job.fixed_courier == c.id or (not job.fixed_courier and not c.on_route))
            out["unallocated"].append({"delivery_id": job.id, "reason": "no_path" if free else "no_capacity"})
    out["status"] = "partial" if out["unallocated"] else "feasible"
