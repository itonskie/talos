#!/usr/bin/env python3
"""Talos brain — the Python "mind" the Go cloud calls into.

Ticket #27 (tracer bullet): stand up the cloud <-> brain wire boundary. This file is
the *server* half. It listens for an HTTP POST from the Go cloud, and answers with a
stub string. No model, no skills, no memory yet — those are later Phase 2 tickets.

The whole point today is to prove the network hop works end to end:

    Go cloud  --(HTTP POST /generate, JSON)-->  here  --(JSON reply)-->  cloud speaks it

Run it:  python3 app.py        (listens on 127.0.0.1:5005)
Zero dependencies — Python standard library only, nothing to pip install.
"""

from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json

# The stub answer the brain returns for every request in this tracer. A fixed,
# recognizable line: when Vector speaks it (or the replay harness prints it), you know
# the round-trip reached the Python brain and came back.
STUB_REPLY = "Hello from the Talos brain. I heard you, but I am not thinking yet."

HOST = "127.0.0.1"
PORT = 5005


class BrainHandler(BaseHTTPRequestHandler):
    """Handles POST /generate: read the prompt, return a stub reply as JSON."""

    def do_POST(self):
        if self.path != "/generate":
            self._send_json(404, {"error": f"unknown path {self.path}"})
            return

        length = int(self.headers.get("Content-Length", 0))
        raw = self.rfile.read(length) if length else b"{}"
        try:
            body = json.loads(raw)
        except json.JSONDecodeError:
            self._send_json(400, {"error": "body is not valid JSON"})
            return

        prompt = body.get("prompt", "")
        # Log the hop so you can watch it in the terminal while the robot talks.
        print(f"brain: received prompt ({len(prompt)} chars)", flush=True)

        self._send_json(200, {"reply": STUB_REPLY})

    def _send_json(self, status, payload):
        data = json.dumps(payload).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    # Quiet the default per-request stderr logging; we print our own line above.
    def log_message(self, fmt, *args):
        pass


def main():
    server = ThreadingHTTPServer((HOST, PORT), BrainHandler)
    print(f"talos brain: listening on http://{HOST}:{PORT} (POST /generate)", flush=True)
    try:
        server.serve_forever()
    except KeyboardInterrupt:
        print("\ntalos brain: shutting down", flush=True)
    finally:
        server.server_close()


if __name__ == "__main__":
    main()
