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
import memory
from llm import LLMError


class FakeLLM:
    """A fake LLM client that returns a fixed reply or raises."""

    def __init__(self, up=True, reply="fake answer"):
        self._up = up
        self._reply = reply

    def is_up(self):
        return self._up

    def chat(self, prompt):
        if isinstance(self._reply, Exception):
            raise self._reply
        return self._reply

    def chat_messages(self, messages, tools=None):
        if isinstance(self._reply, Exception):
            raise self._reply
        return {"role": "assistant", "content": self._reply}


class FakeWaker:
    """A fake GPU waker that can block on an event."""

    def __init__(self):
        self.wake_started = threading.Event()
        self.wake_gate = threading.Event()
        self.calls = 0

    def wake(self):
        self.calls += 1
        self.wake_started.set()
        self.wake_gate.wait(timeout=2.0)


class BrainRoundTripTest(unittest.TestCase):
    def setUp(self):
        # Port 0 -> the OS picks a free port. Daemon thread so a hung server can't
        # keep the test process alive.
        self.server = ThreadingHTTPServer(("127.0.0.1", 0), app.BrainHandler)
        self.port = self.server.server_address[1]
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()

        self.server.brain = None  # Set per test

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

    def test_llm_up_returns_chat_reply(self):
        llm = FakeLLM(up=True, reply="test answer")
        waker = FakeWaker()
        self.server.brain = app.Brain(llm=llm, waker=waker)

        status, body = self._post("/generate", {"prompt": "hello"})
        self.assertEqual(status, 200)
        self.assertEqual(body["reply"], "test answer")

    def test_memory_store_records_the_turn(self):
        store = memory.MemoryStore(":memory:", "owner")
        llm = FakeLLM(up=True, reply="test answer")
        waker = FakeWaker()
        self.server.brain = app.Brain(llm=llm, waker=waker, memory=store)

        prompt = "User asked: what do you like?\n\nYour spoken answer:"
        status, body = self._post("/generate", {"prompt": prompt})
        self.assertEqual(status, 200)
        self.assertEqual(body["reply"], "test answer")

        # The store kept one turn: the extracted transcript and the reply.
        turns = store.recent_turns()
        self.assertEqual(len(turns), 1)
        question, answer = turns[0]
        self.assertEqual(question, "what do you like?")
        self.assertEqual(answer, "test answer")

    def test_llm_down_returns_waking_reply(self):
        llm = FakeLLM(up=False)
        waker = FakeWaker()
        self.server.brain = app.Brain(llm=llm, waker=waker)

        status, body = self._post("/generate", {"prompt": "hello"})
        self.assertEqual(status, 200)
        self.assertEqual(body["reply"], app.WAKING_REPLY)

        # Wait for the wake to start
        waker.wake_started.wait(timeout=1.0)
        waker.wake_gate.set()

    def test_wake_starts_only_once(self):
        llm = FakeLLM(up=False)
        waker = FakeWaker()
        self.server.brain = app.Brain(llm=llm, waker=waker)

        # Call twice quickly while the first wake is still running
        self._post("/generate", {"prompt": "first"})
        self._post("/generate", {"prompt": "second"})

        # Wait for the wake to start
        waker.wake_started.wait(timeout=1.0)

        self.assertEqual(waker.calls, 1, "two quick requests while down must start ONE wake")

        # Release the wake
        waker.wake_gate.set()

    def test_chat_raises_llm_error_returns_502(self):
        llm = FakeLLM(up=True, reply=LLMError("test error"))
        waker = FakeWaker()
        self.server.brain = app.Brain(llm=llm, waker=waker)

        with self.assertRaises(urllib.error.HTTPError) as ctx:
            self._post("/generate", {"prompt": "hello"})

        self.assertEqual(ctx.exception.code, 502)
        error_body = json.loads(ctx.exception.read())
        self.assertIn("error", error_body)

    def test_unknown_path_is_404(self):
        llm = FakeLLM(up=True)
        waker = FakeWaker()
        self.server.brain = app.Brain(llm=llm, waker=waker)

        with self.assertRaises(urllib.error.HTTPError) as ctx:
            self._post("/nope", {"prompt": "hi"})
        self.assertEqual(ctx.exception.code, 404)


if __name__ == "__main__":
    unittest.main()
