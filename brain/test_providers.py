"""Tests for the local-file task provider.

Each test gets its own temp directory, so no test can read or clobber another
test's tasks.json.
"""

import json
import os
import shutil
import tempfile
import unittest

from providers import LocalFileTaskProvider


class LocalFileTaskProviderTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.mkdtemp()
        self.path = os.path.join(self.dir, "tasks.json")
        self.provider = LocalFileTaskProvider(self.path)

    def tearDown(self):
        shutil.rmtree(self.dir, ignore_errors=True)

    def test_missing_file_means_no_tasks(self):
        self.assertFalse(os.path.exists(self.path))
        self.assertEqual(self.provider.open_tasks(), [])

    def test_add_then_read_back(self):
        self.provider.add("Buy coffee")
        self.assertEqual(
            [(t.id, t.text, t.due, t.done) for t in self.provider.open_tasks()],
            [(1, "Buy coffee", None, False)],
        )

    def test_ids_increase(self):
        first = self.provider.add("Buy coffee")
        second = self.provider.add("Call the dentist")
        self.assertEqual((first.id, second.id), (1, 2))

    def test_complete_marks_matching_tasks_done(self):
        self.provider.add("Buy coffee")
        self.provider.add("Call the dentist")
        count = self.provider.complete("dentist")
        self.assertEqual(count, 1)
        self.assertEqual([t.text for t in self.provider.open_tasks()], ["Buy coffee"])

    def test_complete_returns_zero_when_nothing_matches(self):
        self.provider.add("Buy coffee")
        self.assertEqual(self.provider.complete("dentist"), 0)
        # Nothing changed on disk, so the task is still open.
        self.assertEqual([t.text for t in self.provider.open_tasks()], ["Buy coffee"])

    def test_complete_is_case_insensitive_and_matches_a_substring(self):
        self.provider.add("Call THE DENTIST")
        self.assertEqual(self.provider.complete("dentist"), 1)
        self.assertEqual(self.provider.open_tasks(), [])

    def test_complete_ignores_tasks_that_are_already_done(self):
        self.provider.add("Buy coffee")
        self.provider.complete("coffee")
        # Completing the same thing again finds nothing: the task is already done.
        self.assertEqual(self.provider.complete("coffee"), 0)
        self.assertEqual(self.provider.open_tasks(), [])

    def test_order_puts_due_dates_first_earliest_first(self):
        # Added out of order, and with two tasks that have no date at all.
        self.provider.add("Oldest undated")
        self.provider.add("Later", due="2027-01-05")
        self.provider.add("Newest undated")
        self.provider.add("Sooner", due="2026-12-13")
        self.provider.add("Mid", due="2026-12-20")
        self.assertEqual(
            [(t.text, t.due) for t in self.provider.open_tasks()],
            [
                ("Sooner", "2026-12-13"),
                ("Mid", "2026-12-20"),
                ("Later", "2027-01-05"),
                ("Oldest undated", None),
                ("Newest undated", None),
            ],
        )

    def test_completed_tasks_do_not_change_the_order(self):
        self.provider.add("Sooner", due="2026-12-13")
        self.provider.add("Done thing")
        self.provider.add("Also open")
        self.provider.complete("Done thing")
        self.assertEqual(
            [t.text for t in self.provider.open_tasks()], ["Sooner", "Also open"]
        )

    def test_data_persists_across_two_provider_objects(self):
        self.provider.add("Buy coffee", due="2026-12-13")
        # A second object on the same file sees the first one's work...
        other = LocalFileTaskProvider(self.path)
        self.assertEqual([t.text for t in other.open_tasks()], ["Buy coffee"])
        # ...and its work is there for the first object too.
        other.add("Call the dentist")
        self.assertEqual(
            sorted(t.text for t in self.provider.open_tasks()),
            ["Buy coffee", "Call the dentist"],
        )

    def test_the_saved_file_has_the_documented_shape(self):
        self.provider.add("Buy coffee", due="2026-12-13")
        with open(self.path, encoding="utf-8") as f:
            data = json.load(f)
        self.assertEqual(
            data,
            {
                "next_id": 2,
                "tasks": [
                    {"id": 1, "text": "Buy coffee", "due": "2026-12-13", "done": False}
                ],
            },
        )

    def test_no_temp_file_is_left_behind(self):
        self.provider.add("Buy coffee")
        self.assertEqual(sorted(os.listdir(self.dir)), ["tasks.json"])


if __name__ == "__main__":
    unittest.main()