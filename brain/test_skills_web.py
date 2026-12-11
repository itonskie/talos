"""Tests for skills_web.py using a fake SearXNG server. Stdlib only — run with: python3 -m unittest

Each test spins up a fake HTTP server on port 0 to exercise the search skill
without a real search engine.
"""

import json
import threading
import unittest
import urllib.parse
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import skills
import skills_web


def make_result(title, content="", url="https://example.com/page"):
    return {"title": title, "url": url, "content": content}


class FakeSearxngServer(BaseHTTPRequestHandler):
    """A fake SearXNG server that records the request and returns fixed JSON."""

    last_request = None
    response_status = 200
    response_body = {"query": "test", "results": [], "answers": [], "infoboxes": []}

    def do_GET(self):
        FakeSearxngServer.last_request = {
            "path": self.path,
            "headers": dict(self.headers),
        }

        self.send_response(FakeSearxngServer.response_status)
        self.send_header("Content-Type", "application/json")
        data = json.dumps(FakeSearxngServer.response_body).encode("utf-8")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def log_message(self, fmt, *args):
        pass


class SearchTest(unittest.TestCase):
    def setUp(self):
        self.server = ThreadingHTTPServer(("127.0.0.1", 0), FakeSearxngServer)
        self.port = self.server.server_address[1]
        self.thread = threading.Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()

        FakeSearxngServer.last_request = None
        FakeSearxngServer.response_status = 200
        FakeSearxngServer.response_body = {
            "query": "test", "results": [], "answers": [], "infoboxes": [],
        }

    def tearDown(self):
        self.server.shutdown()
        self.server.server_close()

    def base_url(self):
        return f"http://127.0.0.1:{self.port}"

    def test_request_path_and_query_string(self):
        skills_web.search("f1 winner", base_url=self.base_url())

        self.assertIsNotNone(FakeSearxngServer.last_request)
        parsed = urllib.parse.urlparse(FakeSearxngServer.last_request["path"])
        self.assertEqual(parsed.path, "/search")
        params = urllib.parse.parse_qs(parsed.query)
        self.assertEqual(params["q"], ["f1 winner"])
        self.assertEqual(params["format"], ["json"])

    def test_summary_has_answers_titles_and_cuts_long_content(self):
        long_content = "x" * 500
        FakeSearxngServer.response_body = {
            "query": "f1 winner",
            "answers": ["Lewis Hamilton"],
            "results": [
                make_result("Title one", "Short content one"),
                make_result("Title two", "Short content two"),
                make_result("Title three", long_content),
                make_result("Title four", "Short content four"),
                make_result("Title five", "Never shown"),
            ],
        }

        summary = skills_web.search("f1 winner", base_url=self.base_url())

        self.assertIn("Answer: Lewis Hamilton", summary)
        for title in ("Title one", "Title two", "Title three", "Title four"):
            self.assertIn(title, summary)
        # The summary is plain text for the robot's voice — no URLs anywhere.
        self.assertNotIn("https://", summary)
        self.assertNotIn("example.com", summary)
        # Long content is cut to SNIPPET_CHARS; the title line stays short.
        title_three_line = next(line for line in summary.splitlines() if "Title three" in line)
        self.assertEqual(len(title_three_line), len("- Title three: ") + skills_web.SNIPPET_CHARS)

    def test_only_first_four_results_shown(self):
        FakeSearxngServer.response_body = {
            "query": "test",
            "results": [make_result(f"Result {i}") for i in range(6)],
        }

        summary = skills_web.search("test", base_url=self.base_url())
        result_lines = [line for line in summary.splitlines() if line.startswith("- ")]

        self.assertEqual(len(result_lines), 4)
        self.assertIn("- Result 0:", summary)
        self.assertIn("- Result 3:", summary)
        self.assertNotIn("Result 4", summary)
        self.assertNotIn("Result 5", summary)

    def test_empty_results_returns_no_results_found(self):
        FakeSearxngServer.response_body = {"query": "test", "results": []}

        summary = skills_web.search("test", base_url=self.base_url())

        self.assertEqual(summary, "No results found.")

    def test_500_status_returns_error_text(self):
        FakeSearxngServer.response_status = 500

        summary = skills_web.search("test", base_url=self.base_url())

        self.assertTrue(summary.startswith("error:"), summary)

    def test_unreachable_url_returns_error_text(self):
        summary = skills_web.search("test", base_url="http://127.0.0.1:1", timeout=0.5)

        self.assertTrue(summary.startswith("error:"), summary)


class RegistryTest(unittest.TestCase):
    def test_web_search_registered_with_query_required(self):
        self.assertIn("web_search", skills.REGISTRY.skills)
        record = skills.REGISTRY.skills["web_search"]
        self.assertEqual(record.parameters["required"], ["query"])
        self.assertEqual(record.keywords, ())


if __name__ == "__main__":
    unittest.main()