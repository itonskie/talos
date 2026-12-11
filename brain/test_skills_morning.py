"""Tests for the morning_orientation / add_task / complete_task skills.

The skills are registered on the shared skills.REGISTRY, so the tests call them
through REGISTRY.run(...) with providers set via providers.set_providers(...).
Dates are built from date.today(), never hardcoded, so the tests still pass on
the day after they were written.
"""

import os
import shutil
import tempfile
import unittest
from datetime import date, timedelta

import providers
import skills
import skills_morning  # registers the skills on skills.REGISTRY (import side effect)
from providers import Event, LocalFileTaskProvider, NotConnectedCalendar


class FakeCalendar:
    """A calendar that reports itself connected and returns fixed events."""

    def __init__(self, events=()):
        self._events = list(events)

    def connected(self):
        return True

    def events_on(self, day):
        return list(self._events)


class MorningSkillsTest(unittest.TestCase):
    def setUp(self):
        self.dir = tempfile.mkdtemp()
        self.provider = LocalFileTaskProvider(os.path.join(self.dir, "tasks.json"))
        providers.set_providers(self.provider, NotConnectedCalendar())

    def tearDown(self):
        providers.set_providers(None, None)
        shutil.rmtree(self.dir, ignore_errors=True)

    def test_orientation_shows_the_date_line(self):
        result = skills.REGISTRY.run("morning_orientation", {})
        self.assertEqual(
            result.splitlines()[0],
            f"Today is {date.today().strftime('%A %d %B %Y')}.",
        )

    def test_orientation_says_the_calendar_is_not_connected(self):
        result = skills.REGISTRY.run("morning_orientation", {})
        self.assertIn("Calendar: not connected yet.", result.splitlines())

    def test_orientation_shows_connected_calendar_events(self):
        providers.set_providers(
            self.provider, FakeCalendar([Event("09:30", "Standup"), Event("14:00", "Dentist")])
        )
        lines = skills.REGISTRY.run("morning_orientation", {}).splitlines()
        self.assertIn("- 09:30 Standup", lines)
        self.assertIn("- 14:00 Dentist", lines)

    def test_orientation_shows_a_connected_calendar_with_no_events(self):
        providers.set_providers(self.provider, FakeCalendar())
        lines = skills.REGISTRY.run("morning_orientation", {}).splitlines()
        self.assertIn("Calendar: no events today.", lines)

    def test_orientation_treats_a_missing_calendar_as_not_connected(self):
        providers.set_providers(self.provider, None)
        lines = skills.REGISTRY.run("morning_orientation", {}).splitlines()
        self.assertIn("Calendar: not connected yet.", lines)

    def test_orientation_words_each_due_date(self):
        today = date.today()
        self.provider.add("Today task", due=today.isoformat())
        self.provider.add("Tomorrow task", due=(today + timedelta(days=1)).isoformat())
        self.provider.add("Overdue task", due=(today - timedelta(days=2)).isoformat())
        self.provider.add("Later task", due=(today + timedelta(days=9)).isoformat())
        self.provider.add("Open ended task")
        lines = skills.REGISTRY.run("morning_orientation", {}).splitlines()

        self.assertIn("- Today task (due today)", lines)
        self.assertIn("- Tomorrow task (due tomorrow)", lines)
        self.assertIn(f"- Overdue task (overdue since {(today - timedelta(days=2)).isoformat()})", lines)
        self.assertIn(f"- Later task (due {(today + timedelta(days=9)).isoformat()})", lines)
        self.assertIn("- Open ended task", lines)

    def test_orientation_counts_and_lists_open_tasks(self):
        self.provider.add("Buy coffee")
        self.provider.add("Call the dentist")
        lines = skills.REGISTRY.run("morning_orientation", {}).splitlines()
        self.assertIn("Open tasks (2):", lines)
        self.assertIn("- Buy coffee", lines)
        self.assertIn("- Call the dentist", lines)

    def test_orientation_shows_no_tasks_when_the_list_is_empty(self):
        lines = skills.REGISTRY.run("morning_orientation", {}).splitlines()
        self.assertIn("Open tasks: none.", lines)

    def test_orientation_hides_completed_tasks(self):
        self.provider.add("Buy coffee")
        self.provider.complete("coffee")
        lines = skills.REGISTRY.run("morning_orientation", {}).splitlines()
        self.assertIn("Open tasks: none.", lines)

    def test_orientation_shows_at_most_seven_tasks(self):
        for n in range(10):
            self.provider.add(f"Task {n}")
        lines = skills.REGISTRY.run("morning_orientation", {}).splitlines()
        self.assertIn("Open tasks (10):", lines)
        self.assertIn("- Task 6", lines)
        self.assertNotIn("- Task 7", lines)
        self.assertIn("...and 3 more.", lines)

    def test_add_task_without_a_due_date(self):
        result = skills.REGISTRY.run("add_task", {"text": "Buy coffee"})
        self.assertEqual(result, "added: Buy coffee")
        self.assertEqual([t.due for t in self.provider.open_tasks()], [None])

    def test_add_task_with_a_due_date(self):
        result = skills.REGISTRY.run("add_task", {"text": "Buy coffee", "due": "2026-12-20"})
        self.assertEqual(result, "added: Buy coffee (due 2026-12-20)")
        self.assertEqual([t.due for t in self.provider.open_tasks()], ["2026-12-20"])

    def test_add_task_with_an_invalid_due_date_adds_it_without_a_date(self):
        result = skills.REGISTRY.run("add_task", {"text": "Buy coffee", "due": "next Tuesday"})
        self.assertEqual(result, "added: Buy coffee")
        self.assertEqual([t.due for t in self.provider.open_tasks()], [None])

    def test_add_task_with_an_empty_due_date(self):
        result = skills.REGISTRY.run("add_task", {"text": "Buy coffee", "due": ""})
        self.assertEqual(result, "added: Buy coffee")

    def test_complete_task_reports_the_count(self):
        self.provider.add("Buy coffee")
        self.provider.add("Buy milk")
        result = skills.REGISTRY.run("complete_task", {"text": "coffee"})
        self.assertEqual(result, "done: 1 task(s)")

    def test_complete_task_counts_every_match(self):
        self.provider.add("Buy coffee")
        self.provider.add("Coffee beans")
        result = skills.REGISTRY.run("complete_task", {"text": "coffee"})
        self.assertEqual(result, "done: 2 task(s)")

    def test_complete_task_with_no_match(self):
        self.provider.add("Buy coffee")
        result = skills.REGISTRY.run("complete_task", {"text": "dentist"})
        self.assertEqual(result, 'no open task matches "dentist"')


class TasksOffTest(unittest.TestCase):
    def setUp(self):
        providers.set_providers(None, None)

    def tearDown(self):
        providers.set_providers(None, None)

    def test_morning_orientation_returns_error_when_tasks_are_off(self):
        self.assertEqual(
            skills.REGISTRY.run("morning_orientation", {}), "error: tasks are off"
        )

    def test_add_task_returns_error_when_tasks_are_off(self):
        self.assertEqual(
            skills.REGISTRY.run("add_task", {"text": "Buy coffee"}), "error: tasks are off"
        )

    def test_complete_task_returns_error_when_tasks_are_off(self):
        self.assertEqual(
            skills.REGISTRY.run("complete_task", {"text": "coffee"}), "error: tasks are off"
        )


if __name__ == "__main__":
    unittest.main()