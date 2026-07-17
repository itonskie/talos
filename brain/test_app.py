"""Tests for the Talos brain server. Stdlib only (unittest + urllib) so there is
nothing to install — run with:  python3 -m unittest

Each test spins the real handler up on an OS-assigned free port (bind to port 0), so
the tests exercise the actual HTTP path and never collide with a running brain.
"""

import json
import threading
import unittest
import urllib.error
import urllib.request
from http.server import ThreadingHTTPServer

import app


class BrainRoundTripTest(unittest.TestCase):
    def setUp(self):
        # Port 0 -> the OS picks a free port. Daemon thread so a hung server can't
        # keep the test process alive.
        self.server = ThreadingHTTPServer(("127.0.0.1", 0), app.BrainHandler)
        self.port = self.server.server_address[1]
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()

    def tearDown(self):
        self.server.shutdown()
        self.server.server_close()

    def _post(self, path, payload):
        url = f"http://127.0.0.1:{self.port}{path}"
        data = json.dumps(payload).encode("utf-8")
        req = urllib.request.Request(
            url, data=data, headers={"Content-Type": "application/json"}
        )
        with urllib.request.urlopen(req) as resp:
            return resp.status, json.loads(resp.read())

    def test_generate_returns_stub_reply(self):
        status, body = self._post("/generate", {"prompt": "what time is it"})
        self.assertEqual(status, 200)
        self.assertEqual(body["reply"], app.STUB_REPLY)

    def test_unknown_path_is_404(self):
        with self.assertRaises(urllib.error.HTTPError) as ctx:
            self._post("/nope", {"prompt": "hi"})
        self.assertEqual(ctx.exception.code, 404)


if __name__ == "__main__":
    unittest.main()
