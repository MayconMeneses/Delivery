import itertools
import random
import unittest

from route_solver import contract, model


def make(couriers, jobs, max_stops=5, seed=1, budget=2000, starts=0, **params):
    """starts: os primeiros entregadores já estão na rua, cada um com um ponto de partida próprio."""
    r = random.Random(seed)
    pts = [(r.random(), r.random()) for _ in range(jobs + 1 + starts)]
    dist = [[int(abs(a[0] - b[0]) * 5000 + abs(a[1] - b[1]) * 5000) for b in pts] for a in pts]
    return {
        "contract_version": "routing.v2", "run_id": "run",
        "couriers": [{"id": f"c{i}", "profile": "motorcycle", "max_stops": max_stops,
                      "start_node": jobs + 1 + i if i < starts else 0, "on_route": i < starts} for i in range(couriers)],
        "jobs": [{"delivery_id": f"d{i}", "priority": 0, "fixed_courier_id": ""} for i in range(jobs)],
        "matrix": {"distance_m": dist, "duration_s": {"motorcycle": [[x // 7 for x in row] for row in dist]}},
        "params": {"service_s": 180, "courier_use_s": 300, "return_to_origin": False, "budget_ms": budget, **params},
    }


def run(raw):
    return model.solve(contract.parse(raw))


def cost(raw, out):
    prio = {j["delivery_id"]: j["priority"] for j in raw["jobs"]}
    total = 0
    for r in out["routes"]:
        total += raw["params"]["courier_use_s"] + sum(s["arrival_s"] * (1 + prio[s["delivery_id"]]) for s in r["stops"])
    return total


class Model(unittest.TestCase):
    def test_close_to_optimum(self):
        worst = 1
        for seed in range(1, 16):
            raw = make(1, 7, 20, seed)
            t, best = raw["matrix"]["duration_s"]["motorcycle"], None
            for seq in itertools.permutations(range(1, 8)):
                now, node, c = 0, 0, 300
                for j in seq:
                    now += t[node][j]
                    c += now
                    now += 180
                    node = j
                best = c if best is None else min(best, c)
            out = run(raw)
            self.assertEqual(out["status"], "feasible")
            got = cost(raw, out)
            self.assertGreaterEqual(got, best, "abaixo do ótimo: conta errada")
            worst = max(worst, got / best)
        self.assertLess(worst, 1.03)

    def test_capacity(self):
        out = run(make(2, 7, 3))
        self.assertEqual(out["status"], "partial")
        self.assertEqual([u["reason"] for u in out["unallocated"]], ["no_capacity"])
        self.assertTrue(all(len(r["stops"]) <= 3 for r in out["routes"]))

    def test_dropped_is_lowest_priority(self):
        raw = make(1, 3, 2)
        raw["jobs"][0]["priority"] = raw["jobs"][2]["priority"] = 1
        self.assertEqual(run(raw)["unallocated"][0]["delivery_id"], "d1")

    def test_fixed_courier(self):
        raw = make(3, 6)
        raw["jobs"][4]["fixed_courier_id"] = "c2"
        raw["jobs"][5]["fixed_courier_id"] = "desconhecido"
        out = run(raw)
        where = {s["delivery_id"]: r["courier_id"] for r in out["routes"] for s in r["stops"]}
        self.assertEqual(where["d4"], "c2")
        self.assertNotIn("d5", where)

    def test_unreachable_and_missing(self):
        for v in (contract.UNREACHABLE, contract.MISSING):
            raw = make(1, 2)
            for row in raw["matrix"]["distance_m"]:
                row[2] = v
            self.assertEqual(run(raw)["unallocated"], [{"delivery_id": "d1", "reason": "no_path"}])

    def test_profile_without_data(self):
        raw = make(2, 2)
        raw["couriers"][0]["profile"] = "bicycle"
        out = run(raw)
        self.assertEqual([r["courier_id"] for r in out["routes"]], ["c1"])
        self.assertEqual(out["status"], "feasible")

    def test_return_to_origin(self):
        a, b = run(make(1, 1)), run(make(1, 1, return_to_origin=True))
        self.assertGreater(b["routes"][0]["distance_m"], a["routes"][0]["distance_m"])

    def test_return_without_path_drops(self):
        raw = make(1, 1, return_to_origin=True)
        raw["matrix"]["distance_m"][1][0] = contract.UNREACHABLE
        self.assertEqual(run(raw)["status"], "partial")

    def test_on_route_starts_from_own_node(self):
        for seed in range(1, 8):
            raw = make(2, 6, 6, seed, starts=1)
            for j in raw["jobs"][:4]:
                j["fixed_courier_id"] = "c0"  # o que c0 já leva
            raw["couriers"][0]["max_stops"] = 4
            t, start = raw["matrix"]["duration_s"]["motorcycle"], 7
            best = None
            for seq in itertools.permutations(range(1, 5)):
                now, node, c = 0, start, 0  # na rua: sem acionamento
                for j in seq:
                    now += t[node][j]
                    c += now
                    now += 180
                    node = j
                best = c if best is None else min(best, c)
            out = run(raw)
            self.assertEqual(out["status"], "feasible")
            c0 = next(r for r in out["routes"] if r["courier_id"] == "c0")
            self.assertEqual(sorted(s["delivery_id"] for s in c0["stops"]), ["d0", "d1", "d2", "d3"])
            first = int(c0["stops"][0]["delivery_id"][1:]) + 1
            self.assertEqual(c0["stops"][0]["leg_m"], raw["matrix"]["distance_m"][start][first])
            self.assertEqual(sum(s["arrival_s"] for s in c0["stops"]), best)

    def test_on_route_gets_no_new_job(self):
        raw = make(2, 6, 6, starts=1)
        raw["jobs"][0]["fixed_courier_id"] = "c0"  # c0 tem vaga sobrando, mas está na rua
        out = run(raw)
        where = {s["delivery_id"]: r["courier_id"] for r in out["routes"] for s in r["stops"]}
        self.assertEqual(where["d0"], "c0")
        self.assertEqual([d for d, c in where.items() if c == "c0"], ["d0"])
        self.assertEqual(out["status"], "feasible")

    def test_biggest_within_budget(self):
        out = run(make(50, 200, 5, budget=1500))
        self.assertEqual(out["status"], "feasible")
        self.assertLess(out["metrics"]["elapsed_ms"], 2500)


class Contract(unittest.TestCase):
    def test_rejects(self):
        def change(path, value):
            def fn(raw):
                for k in path[:-1]:
                    raw = raw[k]
                raw[path[-1]] = value
            return fn

        cases = {
            "versão": change(["contract_version"], "routing.v0"),
            "sem entregador": change(["couriers"], []),
            "sem entrega": change(["jobs"], []),
            "id repetido": change(["jobs", 1, "delivery_id"], "d0"),
            "limite absurdo": change(["couriers", 0, "max_stops"], 99),
            "booleano como número": change(["params", "service_s"], True),
            "número quebrado": change(["params", "service_s"], 1.5),
            "matriz curta": change(["matrix", "distance_m"], [[0]]),
            "valor desconhecido na matriz": change(["matrix", "distance_m", 0, 1], -3),
            "valor gigante na matriz": change(["matrix", "duration_s", "motorcycle", 0, 1], 10**12),
            "orçamento": change(["params", "budget_ms"], 10**9),
            "retorno ausente": change(["params", "return_to_origin"], None),
            "entregas demais": change(["jobs"], [{}] * 201),
            "partida fora da matriz": change(["couriers", 0, "start_node"], 99),
            "partida em uma entrega": change(["couriers", 0, "start_node"], 1),
            "partida sem estar na rua": change(["couriers", 0, "on_route"], False),
            "na rua ausente": change(["couriers", 1, "on_route"], None),
            "partida sem dono": change(["couriers", 0, "start_node"], 0),
        }
        for name, fn in cases.items():
            with self.subTest(name):
                raw = make(2, 3, starts=1)
                fn(raw)
                with self.assertRaises(contract.InvalidInput):
                    contract.parse(raw)
        for raw in (None, [], "x", 3):
            with self.assertRaises(contract.InvalidInput):
                contract.parse(raw)


if __name__ == "__main__":
    unittest.main()
