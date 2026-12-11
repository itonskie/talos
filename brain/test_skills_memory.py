"""Tests for skills_memory.py — the remember / forget / search_past_chats skills.

The skills are registered on the shared skills.REGISTRY, so the tests call them
through REGISTRY.run(...) with a store set via memory.set_store(...).
"""

import unittest

import memory
import skills
import skills_memory  # registers the skills on skills.REGISTRY (import side effect)


class MemorySkillsTest(unittest.TestCase):
    def setUp(self):
        self.store = memory.MemoryStore(":memory:", "owner")
        memory.set_store(self.store)

    def tearDown(self):
        memory.set_store(None)

    def test_remember_stores_a_fact(self):
        result = skills.REGISTRY.run("remember", {"fact": "likes coffee"})
        self.assertEqual(result, "remembered")
        self.assertEqual(self.store.facts(), ["likes coffee"])

    def test_remember_then_search_past_chats(self):
        skills.REGISTRY.run("remember", {"fact": "likes coffee"})
        # search_past_chats looks through the turn archive, so add one turn.
        self.store.add_turn("what do I like to drink", "you like coffee", ts=1.0)
        found = skills.REGISTRY.run("search_past_chats", {"query": "coffee"})
        self.assertIn("coffee", found)
        self.assertIn("User: what do I like to drink", found)
        self.assertIn("You: you like coffee", found)

    def test_search_past_chats_with_no_history(self):
        result = skills.REGISTRY.run("search_past_chats", {"query": "coffee"})
        self.assertEqual(result, "No earlier conversation found.")

    def test_forget_removes_a_fact(self):
        skills.REGISTRY.run("remember", {"fact": "likes coffee"})
        result = skills.REGISTRY.run("forget", {"fact": "coffee"})
        self.assertEqual(result, "forgot 1 fact(s)")
        self.assertEqual(self.store.facts(), [])


class MemoryOffTest(unittest.TestCase):
    def setUp(self):
        memory.set_store(None)

    def tearDown(self):
        memory.set_store(None)

    def test_remember_returns_error_when_off(self):
        result = skills.REGISTRY.run("remember", {"fact": "likes coffee"})
        self.assertEqual(result, "error: memory is off")

    def test_forget_returns_error_when_off(self):
        result = skills.REGISTRY.run("forget", {"fact": "coffee"})
        self.assertEqual(result, "error: memory is off")

    def test_search_past_chats_returns_error_when_off(self):
        result = skills.REGISTRY.run("search_past_chats", {"query": "coffee"})
        self.assertEqual(result, "error: memory is off")


if __name__ == "__main__":
    unittest.main()