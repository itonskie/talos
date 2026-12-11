"""Tests for llm.py using a fake OpenAI server. Stdlib only — run with: python3 -m unittest

Each test spins up a fake HTTP server on port 0 to exercise the client without
making real network calls.
"""

import json
import threading
import unittest
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from llm import LLMClient, GPUWaker, LLMError


class FakeOpenAIServer(BaseHTTPRequestHandler):
    """A fake OpenAI-compatible server that records requests and returns fixed responses."""

    last_request = None
    response_status = 200
    response_body = {"choices": [{"message": {"content": "fake reply"}}]}

    def do_POST(self):
        length = int(self.headers.get("Content-Length", 0))
        raw = self.rfile.read(length) if length else b"{}"
        body = json.loads(raw)

        FakeOpenAIServer.last_request = {
            "path": self.path,
            "headers": dict(self.headers),
            "body": body,
        }

        self.send_response(FakeOpenAIServer.response_status)
        self.send_header("Content-Type", "application/json")
        data = json.dumps(FakeOpenAIServer.response_body).encode("utf-8")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        FakeOpenAIServer.last_request = {"path": self.path, "headers": dict(self.headers)}

        self.send_response(FakeOpenAIServer.response_status)
        self.send_header("Content-Type", "application/json")
        data = json.dumps({"data": []}).encode("utf-8")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def log_message(self, fmt, *args):
        pass


class LLMClientTest(unittest.TestCase):
    def setUp(self):
        self.server = ThreadingHTTPServer(("127.0.0.1", 0), FakeOpenAIServer)
        self.port = self.server.server_address[1]
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()

        FakeOpenAIServer.last_request = None
        FakeOpenAIServer.response_status = 200
        FakeOpenAIServer.response_body = {"choices": [{"message": {"content": "fake reply"}}]}

    def tearDown(self):
        self.server.shutdown()
        self.server.server_close()

    def test_chat_sends_correct_body_and_returns_content(self):
        client = LLMClient(base_url=f"http://127.0.0.1:{self.port}/v1", model="test-model")
        reply = client.chat("hello")

        self.assertEqual(reply, "fake reply")
        self.assertIsNotNone(FakeOpenAIServer.last_request)
        self.assertEqual(FakeOpenAIServer.last_request["path"], "/v1/chat/completions")

        body = FakeOpenAIServer.last_request["body"]
        self.assertEqual(body["model"], "test-model")
        self.assertEqual(body["max_tokens"], 200)
        self.assertEqual(body["reasoning_effort"], "none")
        self.assertEqual(body["messages"], [{"role": "user", "content": "hello"}])

    def test_chat_messages_sends_tools_only_when_given(self):
        client = LLMClient(base_url=f"http://127.0.0.1:{self.port}/v1", model="test-model")
        messages = [{"role": "user", "content": "hello"}]

        client.chat_messages(messages)
        body = FakeOpenAIServer.last_request["body"]
        self.assertEqual(body["messages"], messages)
        self.assertNotIn("tools", body)

        tools = [{"type": "function", "function": {
            "name": "get_time", "description": "Get the time.",
            "parameters": {"type": "object", "properties": {}, "required": []},
        }}]
        client.chat_messages(messages, tools)
        body = FakeOpenAIServer.last_request["body"]
        self.assertEqual(body["tools"], tools)

    def test_chat_messages_returns_message_with_tool_calls(self):
        FakeOpenAIServer.response_body = {"choices": [{"message": {
            "role": "assistant",
            "content": None,
            "tool_calls": [{"id": "call_1", "type": "function",
                            "function": {"name": "get_time", "arguments": "{}"}}],
        }}]}
        client = LLMClient(base_url=f"http://127.0.0.1:{self.port}/v1", model="test-model")
        message = client.chat_messages([{"role": "user", "content": "hello"}])

        # Empty content is fine when the model answered with a tool call.
        self.assertIsNone(message["content"])
        self.assertEqual(message["tool_calls"][0]["function"]["name"], "get_time")

    def test_chat_raises_on_500(self):
        FakeOpenAIServer.response_status = 500
        client = LLMClient(base_url=f"http://127.0.0.1:{self.port}/v1", model="test-model")

        with self.assertRaises(LLMError):
            client.chat("hello")

    def test_chat_raises_on_invalid_json(self):
        class InvalidJSONServer(BaseHTTPRequestHandler):
            def do_POST(self):
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.end_headers()
                self.wfile.write(b"not json")

            def log_message(self, fmt, *args):
                pass

        bad_server = ThreadingHTTPServer(("127.0.0.1", 0), InvalidJSONServer)
        bad_port = bad_server.server_address[1]
        bad_thread = threading.Thread(target=bad_server.serve_forever, daemon=True)
        bad_thread.start()

        client = LLMClient(base_url=f"http://127.0.0.1:{bad_port}/v1", model="test-model")
        with self.assertRaises(LLMError):
            client.chat("hello")

        bad_server.shutdown()
        bad_server.server_close()

    def test_chat_raises_on_unreachable_url(self):
        client = LLMClient(base_url="http://127.0.0.1:1/v1", model="test-model", timeout=0.5)
        with self.assertRaises(LLMError):
            client.chat("hello")

    def test_is_up_true_when_200(self):
        client = LLMClient(base_url=f"http://127.0.0.1:{self.port}/v1", model="test-model")
        self.assertTrue(client.is_up())
        self.assertEqual(FakeOpenAIServer.last_request["path"], "/v1/models")

    def test_is_up_false_when_unreachable(self):
        client = LLMClient(base_url="http://127.0.0.1:1/v1", model="test-model")
        self.assertFalse(client.is_up())


class GPUWakerTest(unittest.TestCase):
    def setUp(self):
        self.server = ThreadingHTTPServer(("127.0.0.1", 0), FakeOpenAIServer)
        self.port = self.server.server_address[1]
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()

        FakeOpenAIServer.last_request = None
        FakeOpenAIServer.response_status = 200
        FakeOpenAIServer.response_body = {"ok": True}

    def tearDown(self):
        self.server.shutdown()
        self.server.server_close()

    def test_wake_sends_correct_body_and_header(self):
        waker = GPUWaker(mode_url=f"http://127.0.0.1:{self.port}/mode", api_key="secret123")
        waker.wake()

        self.assertIsNotNone(FakeOpenAIServer.last_request)
        self.assertEqual(FakeOpenAIServer.last_request["path"], "/mode")
        self.assertEqual(
            FakeOpenAIServer.last_request["headers"].get("Authorization"), "Bearer secret123"
        )

        body = FakeOpenAIServer.last_request["body"]
        self.assertEqual(body["mode"], "qwen4")
        self.assertEqual(body["variant"], "base")

    def test_wake_raises_on_ok_false(self):
        FakeOpenAIServer.response_body = {"ok": False}
        waker = GPUWaker(mode_url=f"http://127.0.0.1:{self.port}/mode", api_key=None)

        with self.assertRaises(LLMError):
            waker.wake()


if __name__ == "__main__":
    unittest.main()