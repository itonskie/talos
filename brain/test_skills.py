"""Tests for skills.py. Stdlib only — run with: python3 -m unittest

Each test uses a fresh Registry() so registrations never leak between tests.
"""

import unittest

from skills import Registry


class DecoratorTest(unittest.TestCase):
    def setUp(self):
        self.registry = Registry()

    def test_schema_from_signature_and_docstring(self):
        @self.registry.skill()
        def f(city: str, days: int = 3) -> str:
            """Look up the weather for a city."""
            return f"{city}: {days} days"

        skill = self.registry.skills["f"]
        self.assertEqual(skill.name, "f")
        self.assertEqual(skill.description, "Look up the weather for a city.")
        self.assertEqual(skill.parameters, {
            "type": "object",
            "properties": {
                "city": {"type": "string"},
                "days": {"type": "integer"},
            },
            "required": ["city"],
        })

    def test_type_hints_map_to_json_types(self):
        @self.registry.skill()
        def g(temp: float, sunny: bool) -> str:
            """Check the weather."""
            return "ok"

        params = self.registry.skills["g"].parameters
        self.assertEqual(params["properties"]["temp"], {"type": "number"})
        self.assertEqual(params["properties"]["sunny"], {"type": "boolean"})
        self.assertEqual(params["required"], ["temp", "sunny"])

    def test_no_params_gives_empty_schema(self):
        @self.registry.skill()
        def h() -> str:
            """No inputs here."""
            return "ok"

        params = self.registry.skills["h"].parameters
        self.assertEqual(params, {"type": "object", "properties": {}, "required": []})


class ToolFormatTest(unittest.TestCase):
    def setUp(self):
        self.registry = Registry()

        @self.registry.skill(keywords=("weather",))
        def get_weather(city: str) -> str:
            """Get the weather for a city."""
            return f"{city}: sunny"

    def test_openai_tools_shape(self):
        tools = self.registry.openai_tools()
        self.assertEqual(tools, [{
            "type": "function",
            "function": {
                "name": "get_weather",
                "description": "Get the weather for a city.",
                "parameters": {
                    "type": "object",
                    "properties": {"city": {"type": "string"}},
                    "required": ["city"],
                },
            },
        }])

    def test_mcp_tools_shape(self):
        tools = self.registry.mcp_tools()
        self.assertEqual(tools, [{
            "name": "get_weather",
            "description": "Get the weather for a city.",
            "inputSchema": {
                "type": "object",
                "properties": {"city": {"type": "string"}},
                "required": ["city"],
            },
        }])


class RunTest(unittest.TestCase):
    def setUp(self):
        self.registry = Registry()

        @self.registry.skill()
        def boom() -> str:
            """Always raises."""
            raise ValueError("skill exploded")

        @self.registry.skill()
        def hello(name: str) -> str:
            """Say hello."""
            return f"hello {name}"

    def test_run_unknown_skill_returns_error(self):
        result = self.registry.run("nope", {})
        self.assertTrue(result.startswith("error:"))
        self.assertIn("nope", result)

    def test_run_raising_skill_returns_error(self):
        result = self.registry.run("boom", {})
        self.assertEqual(result, "error: skill exploded")

    def test_run_passes_args(self):
        self.assertEqual(self.registry.run("hello", {"name": "ada"}), "hello ada")


class MatchKeywordsTest(unittest.TestCase):
    def setUp(self):
        self.registry = Registry()

        @self.registry.skill(keywords=("what time", "the time"))
        def get_time() -> str:
            """Get the time."""
            return "12:00"

        @self.registry.skill(keywords=("weather",))
        def get_weather(city: str) -> str:
            """Get the weather."""
            return "sunny"

    def test_match_is_case_insensitive(self):
        skill = self.registry.match_keywords("Well, WHAT TIME is it?")
        self.assertIsNotNone(skill)
        self.assertEqual(skill.name, "get_time")

    def test_skips_skills_with_required_params(self):
        # "weather" is a keyword of get_weather, but it needs a city, so the
        # fast path must skip it and find nothing.
        self.assertIsNone(self.registry.match_keywords("what's the weather?"))

    def test_no_match_returns_none(self):
        self.assertIsNone(self.registry.match_keywords("tell me a joke"))


if __name__ == "__main__":
    unittest.main()