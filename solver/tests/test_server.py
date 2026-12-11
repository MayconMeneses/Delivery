import http.client
import json
import threading
import unittest

from route_solver.server import Service, make_server

from .test_model import make

TOKEN = "t" * 32  # fictício


class Server(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.service = Service(TOKEN)
        cls.service.warm()
        cls.server = make_server(cls.service, "127.0.0.1", 0)
        threading.Thread(target=cls.server.serve_forever, daemon=True).start()

    @classmethod
    def tearDownClass(cls):
        cls.server.shutdown()
        cls.server.server_close()
        cls.service.close()

    def call(self, method, path, body=None, token=TOKEN, headers=None):
        c = http.client.HTTPConnection(*self.server.server_address, timeout=30)
        h = {"Authorization": f"Bearer {token}"} if token else {}
        c.request(method, path, body, {**h, **(headers or {})})
        r = c.getresponse()
        data = json.loads(r.read())
        c.close()
        return r.status, data

    def test_health_is_open(self):
        self.assertEqual(self.call("GET", "/healthz", token="")[0], 200)

    def test_needs_token(self):
        body = json.dumps(make(1, 2))
        for token in ("", "x", TOKEN + "t", "é" * 5):
            h = {"Authorization": ("Bearer " + token).encode("utf-8")}
            self.assertEqual(self.call("POST", "/v1/solve", body, token="", headers=h)[0], 401)

    def test_solve(self):
        status, out = self.call("POST", "/v1/solve", json.dumps(make(2, 4)))
        self.assertEqual((status, out["status"], out["engine"]), (200, "feasible", "or-tools-routing"))

    def test_bad_requests(self):
        self.assertEqual(self.call("POST", "/v1/solve", "{")[0], 400)
        self.assertEqual(self.call("POST", "/v1/solve", "[" * 100_000)[0], 400)
        self.assertEqual(self.call("POST", "/v1/solve", "{}")[0], 422)
        self.assertEqual(self.call("POST", "/outra", "{}")[0], 404)
        self.assertEqual(self.call("POST", "/v1/solve", "", headers={"Content-Length": "999999999"})[0], 413)

    def test_busy_answers_503_and_recovers(self):
        for _ in range(2):
            self.service._slots.acquire()
        try:
            self.assertEqual(self.call("POST", "/v1/solve", json.dumps(make(1, 2)))[0], 503)
        finally:
            for _ in range(2):
                self.service._slots.release()
        self.assertEqual(self.call("POST", "/v1/solve", json.dumps(make(1, 2)))[0], 200)


if __name__ == "__main__":
    unittest.main()
