"""Tests for memory.py — the facts notepad and the turn archive.

The facts/turns/search tests use an in-memory database (":memory:"). The
persistence and cross-person tests need two stores sharing one database, so
they use a temp file.
"""

import os
import tempfile
import unittest

import memory
from memory import MemoryStore


class FactTest(unittest.TestCase):
    def setUp(self):
        self.store = MemoryStore(":memory:", "owner")

    def test_add_fact_returns_remembered(self):
        self.assertEqual(self.store.add_fact("likes coffee"), "remembered")

    def test_facts_are_oldest_first(self):
        self.store.add_fact("first")
        self.store.add_fact("second")
        self.assertEqual(self.store.facts(), ["first", "second"])

    def test_add_fact_strips_whitespace(self):
        self.store.add_fact("  likes tea  ")
        self.assertEqual(self.store.facts(), ["likes tea"])

    def test_empty_fact_is_rejected(self):
        self.assertEqual(self.store.add_fact("   "), "error: empty fact")
        self.assertEqual(self.store.facts(), [])

    def test_duplicate_fact_is_rejected_case_insensitively(self):
        self.store.add_fact("likes coffee")
        self.assertEqual(self.store.add_fact("LIKES COFFEE"), "already known")
        self.assertEqual(self.store.facts(), ["likes coffee"])

    def test_fact_cap_drops_the_oldest(self):
        original = memory.FACT_CAP
        memory.FACT_CAP = 3
        try:
            self.store.add_fact("one")
            self.store.add_fact("two")
            self.store.add_fact("three")
            self.store.add_fact("four")  # cap reached -> "one" is dropped
            self.assertEqual(self.store.facts(), ["two", "three", "four"])
        finally:
            memory.FACT_CAP = original

    def test_facts_of_another_person_are_invisible(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = os.path.join(tmp, "memory.db")
            owner = MemoryStore(path, "owner")
            guest = MemoryStore(path, "guest")
            owner.add_fact("owner fact")
            guest.add_fact("guest fact")
            self.assertEqual(owner.facts(), ["owner fact"])
            self.assertEqual(guest.facts(), ["guest fact"])


class ForgetTest(unittest.TestCase):
    def setUp(self):
        self.store = MemoryStore(":memory:", "owner")

    def test_forget_by_substring(self):
        self.store.add_fact("likes coffee")
        self.store.add_fact("likes tea")
        self.store.add_fact("has a dog")
        self.assertEqual(self.store.forget_fact("coffee"), "forgot 1 fact(s)")
        self.assertEqual(self.store.facts(), ["likes tea", "has a dog"])

    def test_forget_is_case_insensitive(self):
        self.store.add_fact("Likes Coffee")
        self.assertEqual(self.store.forget_fact("COFFEE"), "forgot 1 fact(s)")
        self.assertEqual(self.store.facts(), [])

    def test_forget_no_match(self):
        self.store.add_fact("likes coffee")
        self.assertEqual(self.store.forget_fact("pizza"), "forgot 0 fact(s)")
        self.assertEqual(self.store.facts(), ["likes coffee"])


class TurnTest(unittest.TestCase):
    def setUp(self):
        self.store = MemoryStore(":memory:", "owner")

    def test_recent_turns_oldest_first_and_limited(self):
        for i in range(6):
            self.store.add_turn(f"q{i}", f"a{i}", ts=float(i))
        self.assertEqual(
            self.store.recent_turns(n=3),
            [("q3", "a3"), ("q4", "a4"), ("q5", "a5")],
        )

    def test_recent_turns_default_limit_is_recent_turns_constant(self):
        for i in range(6):
            self.store.add_turn(f"q{i}", f"a{i}", ts=float(i))
        turns = self.store.recent_turns()
        self.assertEqual(len(turns), memory.RECENT_TURNS)
        self.assertEqual(turns[0], ("q2", "a2"))  # oldest of the last RECENT_TURNS


class SearchTest(unittest.TestCase):
    def setUp(self):
        self.store = MemoryStore(":memory:", "owner")

    def test_search_finds_a_turn_by_a_word_in_the_answer(self):
        self.store.add_turn("what time is it", "the time is noon", ts=1.0)
        self.store.add_turn("hello", "hi there", ts=2.0)
        hits = self.store.search("noon")
        self.assertEqual(len(hits), 1)
        self.assertEqual(hits[0][1], "what time is it")
        self.assertEqual(hits[0][2], "the time is noon")

    def test_search_ranks_a_better_match_first(self):
        # Same length, but "cat" appears three times in the first answer.
        self.store.add_turn("q1", "cat cat cat", ts=1.0)
        self.store.add_turn("q2", "cat dog dog", ts=2.0)
        hits = self.store.search("cat")
        self.assertEqual(len(hits), 2)
        self.assertEqual(hits[0][1], "q1")  # more occurrences -> better rank

    def test_search_is_limited(self):
        for i in range(6):
            self.store.add_turn(f"q{i}", f"answer {i} about cats", ts=float(i))
        hits = self.store.search("cats", limit=3)
        self.assertEqual(len(hits), 3)

    def test_search_ignores_other_people(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = os.path.join(tmp, "memory.db")
            owner = MemoryStore(path, "owner")
            guest = MemoryStore(path, "guest")
            owner.add_turn("q", "owner answer about cats", ts=1.0)
            guest.add_turn("q", "guest answer about cats", ts=2.0)
            hits = owner.search("cats")
            self.assertEqual(len(hits), 1)
            self.assertEqual(hits[0][2], "owner answer about cats")

    def test_search_survives_punctuation(self):
        self.store.add_turn("hello", "hi", ts=1.0)
        # Punctuation must not raise; the words are extracted and OR-ed.
        hits = self.store.search("what's \"up\"?")
        self.assertIsInstance(hits, list)

    def test_search_with_no_usable_words_returns_empty(self):
        self.store.add_turn("hello", "hi", ts=1.0)
        self.assertEqual(self.store.search("!!! ???"), [])


class ContextTest(unittest.TestCase):
    def test_empty_store_gives_empty_context(self):
        store = MemoryStore(":memory:", "owner")
        self.assertEqual(store.context(), "")

    def test_context_lists_facts_then_recent_turns(self):
        store = MemoryStore(":memory:", "owner")
        store.add_fact("likes coffee")
        store.add_turn("hello", "hi there", ts=1.0)
        context = store.context()
        self.assertIn("Known facts about the user:", context)
        self.assertIn("- likes coffee", context)
        self.assertIn("Recent conversation:", context)
        self.assertIn("User: hello", context)
        self.assertIn("You: hi there", context)

    def test_context_omits_empty_parts(self):
        store = MemoryStore(":memory:", "owner")
        store.add_fact("likes coffee")
        context = store.context()
        self.assertIn("Known facts about the user:", context)
        self.assertNotIn("Recent conversation:", context)


class PersistenceTest(unittest.TestCase):
    def test_data_persists_across_two_stores_on_one_file(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = os.path.join(tmp, "memory.db")
            first = MemoryStore(path, "owner")
            first.add_fact("likes coffee")
            first.add_turn("hello", "hi there", ts=1.0)

            second = MemoryStore(path, "owner")
            self.assertEqual(second.facts(), ["likes coffee"])
            self.assertEqual(second.recent_turns(), [("hello", "hi there")])


if __name__ == "__main__":
    unittest.main()