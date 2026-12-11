"""Tests for agent.py using a scripted fake LLM. Stdlib only — no network.

The fake returns queued replies and records every call, so tests can check
both the final answer and what the agent sent the model along the way.
"""

import unittest

from agent import extract_transcript, run_agent
from skills import Registry


class ScriptedLLM:
    """A fake LLM that returns queued replies and records every call."""

    def __init__(self, replies):
        self.replies = list(replies)
        self.calls = []  # one (messages, tools) tuple per chat_messages call

    def chat_messages(self, messages, tools=None):
        self.calls.append((messages, tools))
        return self.replies.pop(0)


class AlwaysToolLLM:
    """A fake LLM that always answers with a tool call, forever."""

    def __init__(self):
        self.calls = 0

    def chat_messages(self, messages, tools=None):
        self.calls += 1
        return {
            "role": "assistant",
            "content": None,
            "tool_calls": [{
                "id": f"call_{self.calls}",
                "type": "function",
                "function": {"name": "noop", "arguments": "{}"},
            }],
        }


PROMPT = "You are Vector, a robot.\n\nUser asked: what time is it?\n\nYour spoken answer:"


class FastPathTest(unittest.TestCase):
    def test_keyword_match_runs_skill_with_one_llm_call(self):
        registry = Registry()
        ran = []

        @registry.skill(keywords=("what time",))
        def get_time() -> str:
            """Get the current local time."""
            ran.append({})
            return "12:34"

        llm = ScriptedLLM([{"role": "assistant", "content": "It is 12:34."}])
        reply = run_agent(llm, PROMPT, registry)

        # The skill ran with no arguments, and the model was asked only once
        # (to phrase the answer — no tool-choice round needed).
        self.assertEqual(ran, [{}])
        self.assertEqual(reply, "It is 12:34.")
        self.assertEqual(len(llm.calls), 1)

        # That one call carried the skill result as a tool message, and no tools.
        messages, tools = llm.calls[0]
        self.assertIsNone(tools)
        tool_messages = [m for m in messages if m.get("role") == "tool"]
        self.assertEqual(len(tool_messages), 1)
        self.assertEqual(tool_messages[0]["content"], "12:34")
        self.assertEqual(tool_messages[0]["tool_call_id"], "fastpath")


class ToolCallTest(unittest.TestCase):
    def setUp(self):
        self.registry = Registry()
        self.seen = {}

        @self.registry.skill()
        def get_weather(city: str) -> str:
            """Get the weather for a city."""
            self.seen["city"] = city
            return "Sunny, 22C"

    def test_model_tool_call_then_plain_answer(self):
        replies = [
            {
                "role": "assistant",
                "content": None,
                "tool_calls": [{
                    "id": "call_1",
                    "type": "function",
                    "function": {"name": "get_weather", "arguments": '{"city": "Paris"}'},
                }],
            },
            {"role": "assistant", "content": "It's sunny in Paris."},
        ]
        llm = ScriptedLLM(replies)
        prompt = "User asked: weather in Paris?\n\nYour spoken answer:"
        reply = run_agent(llm, prompt, self.registry)

        # The skill got the model's arguments, the final answer came back,
        # and the model was asked exactly twice.
        self.assertEqual(self.seen, {"city": "Paris"})
        self.assertEqual(reply, "It's sunny in Paris.")
        self.assertEqual(len(llm.calls), 2)

        # The second call carried the tool result back to the model.
        messages, tools = llm.calls[1]
        self.assertEqual(tools, self.registry.openai_tools())
        tool_messages = [m for m in messages if m.get("role") == "tool"]
        self.assertEqual(len(tool_messages), 1)
        self.assertEqual(tool_messages[0]["tool_call_id"], "call_1")
        self.assertEqual(tool_messages[0]["content"], "Sunny, 22C")

    def test_bad_tool_arguments_become_an_error_result(self):
        replies = [
            {
                "role": "assistant",
                "content": None,
                "tool_calls": [{
                    "id": "call_1",
                    "type": "function",
                    "function": {"name": "get_weather", "arguments": "{not json"},
                }],
            },
            {"role": "assistant", "content": "I could not check the weather."},
        ]
        llm = ScriptedLLM(replies)
        prompt = "User asked: weather in Paris?\n\nYour spoken answer:"
        reply = run_agent(llm, prompt, self.registry)

        # The skill never ran; the model saw the parse error and answered anyway.
        self.assertEqual(self.seen, {})
        self.assertEqual(reply, "I could not check the weather.")
        messages, _ = llm.calls[1]
        tool_messages = [m for m in messages if m.get("role") == "tool"]
        self.assertEqual(tool_messages[0]["content"], "error: bad arguments")


class MaxStepsTest(unittest.TestCase):
    def test_gives_up_after_max_steps(self):
        registry = Registry()

        @registry.skill()
        def noop() -> str:
            """Does nothing."""
            return "ok"

        llm = AlwaysToolLLM()
        reply = run_agent(llm, "User asked: something complex", registry, max_steps=3)

        # 3 tool rounds + 1 forced final call without tools; the fake still has no text.
        self.assertEqual(reply, "Sorry, I got stuck on that one.")
        self.assertEqual(llm.calls, 4)

    def test_forced_final_answer_after_max_steps(self):
        registry = Registry()

        @registry.skill()
        def noop() -> str:
            """Does nothing."""
            return "ok"

        class ToolsThenText(AlwaysToolLLM):
            def chat_messages(self, messages, tools=None):
                if tools is None:  # the forced final call
                    self.calls += 1
                    return {"role": "assistant", "content": "Best answer so far."}
                return super().chat_messages(messages, tools)

        llm = ToolsThenText()
        reply = run_agent(llm, "User asked: something complex", registry, max_steps=2)
        self.assertEqual(reply, "Best answer so far.")
        self.assertEqual(llm.calls, 3)


class ExtractTranscriptTest(unittest.TestCase):
    def test_extracts_between_marker_and_answer(self):
        prompt = "You are Vector.\n\nUser asked: what time is it?\n\nYour spoken answer:"
        self.assertEqual(extract_transcript(prompt), "what time is it?")

    def test_without_marker_returns_whole_prompt(self):
        self.assertEqual(extract_transcript("  just a question  "), "just a question")

    def test_marker_without_trailing_section(self):
        self.assertEqual(extract_transcript("User asked: hello there"), "hello there")


class ContextTest(unittest.TestCase):
    def test_context_is_appended_to_the_system_message(self):
        registry = Registry()
        llm = ScriptedLLM([{"role": "assistant", "content": "ok"}])
        run_agent(
            llm,
            "User asked: hello",
            registry,
            context="Known facts about the user:\n- likes coffee",
        )

        messages, _ = llm.calls[0]
        system = next(m for m in messages if m["role"] == "system")
        self.assertIn("Known facts about the user:", system["content"])
        self.assertIn("- likes coffee", system["content"])

    def test_without_context_the_system_message_is_unchanged(self):
        registry = Registry()
        llm = ScriptedLLM([{"role": "assistant", "content": "ok"}])
        run_agent(llm, "User asked: hello", registry)

        messages, _ = llm.calls[0]
        system = next(m for m in messages if m["role"] == "system")
        self.assertNotIn("Known facts", system["content"])


if __name__ == "__main__":
    unittest.main()