import json
import threading
import unittest
from http.server import BaseHTTPRequestHandler, HTTPServer

from strata_flags import (
    Client,
    EvalContext,
    DEFAULT,
    KILL_SWITCH,
    PERCENTAGE,
    TARGETING_MATCH,
    bucket,
    evaluate_flag,
)


class FakeResponse:
    def __init__(self, payload):
        self.payload = payload

    def read(self):
        return json.dumps(self.payload).encode("utf-8")

    def __enter__(self):
        return self

    def __exit__(self, *args):
        return False


def flag():
    return {
        "key": "checkout.new",
        "variants": {"off": False, "on": True, "blue": "blue"},
        "defaultVariant": "off",
        "targeting": [
            {"attribute": "partition", "operator": "in", "values": ["payments"], "variant": "on"}
        ],
        "rollout": {"percentage": 100, "stickiness": {"attribute": "user_id", "salt": "2026-12"}},
    }


class EvaluateTests(unittest.TestCase):
    def test_resolution_order(self):
        ctx = EvalContext("default", "payments", {"user_id": "alice"})
        result = evaluate_flag(flag(), ctx, "fallback")
        self.assertEqual(result.value, True)
        self.assertEqual(result.reason, TARGETING_MATCH)

        disabled = dict(flag(), disabled=True)
        result = evaluate_flag(disabled, ctx, "fallback")
        self.assertEqual(result.reason, "DISABLED")
        self.assertEqual(result.value, "fallback")

        killed = dict(flag(), killSwitch=True)
        result = evaluate_flag(killed, ctx, "fallback")
        self.assertEqual(result.reason, KILL_SWITCH)
        self.assertEqual(result.value, False)

        # Percentage path when targeting does not match.
        result = evaluate_flag(flag(), EvalContext("default", "other", {"user_id": "alice"}), "fallback")
        self.assertEqual(result.reason, PERCENTAGE)
        self.assertEqual(result.value, True)

        # Deterministic bucketing.
        b1 = bucket("k", EvalContext(attributes={"user_id": "alice"}), {"salt": "s"})
        b2 = bucket("k", EvalContext(attributes={"user_id": "alice"}), {"salt": "s"})
        self.assertEqual(b1, b2)
        self.assertGreaterEqual(b1, 0)
        self.assertLess(b1, 100)
        self.assertEqual(bucket("checkout.new", EvalContext(attributes={"user_id": "alice"}), {"attribute": "user_id", "salt": "2026-12"}), 3.19)


class ClientTests(unittest.TestCase):
    def test_snapshot_and_refresh(self):
        client = Client("http://example.test", "token", "default", "payments")
        calls = []

        def opener(req, timeout=10.0):
            calls.append(req.full_url)
            return FakeResponse({"version": 3, "flags": [flag()]})

        client._opener = opener
        client.refresh()
        self.assertEqual(client.version, 3)
        result = client.evaluate("checkout.new", EvalContext(partition="payments"), "fallback")
        self.assertEqual(result.value, True)
        missing = client.evaluate("missing", None, "fallback")
        self.assertEqual(missing.value, "fallback")
        self.assertIn("/v1/flags?", calls[0])

    def test_polling(self):
        client = Client("http://example.test", "", "default", "payments", poll_interval=0.02)

        def opener(req, timeout=10.0):
            return FakeResponse({"version": 4, "flags": [flag()]})

        client._opener = opener
        stop = threading.Event()
        thread = client.start_polling(stop)
        for _ in range(50):
            if client.version == 4:
                break
            stop.wait(0.01)
        stop.set()
        thread.join(timeout=1)
        self.assertEqual(client.version, 4)

    def test_real_http_server(self):
        payload = {"version": 5, "flags": [flag()]}

        class Handler(BaseHTTPRequestHandler):
            def do_GET(self):
                body = json.dumps(payload).encode("utf-8")
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(body)))
                self.end_headers()
                self.wfile.write(body)

            def log_message(self, *args):
                return

        server = HTTPServer(("127.0.0.1", 0), Handler)
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            client = Client(f"http://127.0.0.1:{server.server_port}", "", "default", "payments")
            client.refresh()
            self.assertEqual(client.version, 5)
            self.assertEqual(client.evaluate("checkout.new", EvalContext(partition="payments"), "x").value, True)
        finally:
            server.shutdown()
            server.server_close()


if __name__ == "__main__":
    unittest.main()
