#!/usr/bin/env python3
"""Data sources for the morning skills, behind small swappable interfaces.

Two providers, each described by a Protocol (a structural interface: any object
with the right methods fits, no inheritance needed):

* **TaskProvider** — the to-do list. Tonight's implementation is one JSON file
  on disk (LocalFileTaskProvider). A hosted task service can replace it later
  without touching a skill.
* **CalendarProvider** — today's events. Google Calendar needs the user's OAuth
  login, which does not exist yet, so the only implementation is
  NotConnectedCalendar: it answers "not connected" and returns no events.

Like memory.py, the process-wide objects are module-level and set once at
startup (app.build_brain_from_env) with set_providers(). The skills read them
with get_tasks() / get_calendar() and treat None as "off".
"""

import json
import os
import threading
from dataclasses import dataclass
from datetime import date
from typing import Protocol


@dataclass
class Task:
    """One to-do item. `due` is "YYYY-MM-DD", or None for an open-ended task."""

    id: int
    text: str
    due: str | None = None
    done: bool = False


@dataclass
class Event:
    """One calendar entry for a day. `start` is 24-hour "HH:MM"."""

    start: str
    title: str


class TaskProvider(Protocol):
    """Where tasks come from and go to."""

    def open_tasks(self) -> list[Task]: ...

    def add(self, text: str, due: str | None = None) -> Task: ...

    def complete(self, text: str) -> int:
        """Mark done every open task whose text contains `text` (case-insensitive).

        Returns how many tasks were marked.
        """
        ...


class CalendarProvider(Protocol):
    """Where the day's events come from."""

    def connected(self) -> bool: ...

    def events_on(self, day: date) -> list[Event]: ...


class LocalFileTaskProvider:
    """Tasks in one JSON file: {"next_id": 1, "tasks": [{"id":..,"text":..,"due":..,"done":..}]}.

    A missing file means no tasks. Writes go to a temp file then os.replace (atomic).
    A threading.Lock guards read-modify-write.
    """

    def __init__(self, path: str):
        self.path = path
        self._lock = threading.Lock()

    # ---- reading -----------------------------------------------------------

    def _load(self) -> tuple[int, list[Task]]:
        """The (next_id, tasks) pair from the file. A missing file means nothing saved yet."""
        try:
            with open(self.path, encoding="utf-8") as f:
                data = json.load(f)
        except FileNotFoundError:
            return 1, []
        tasks = [
            Task(
                id=row["id"],
                text=row["text"],
                due=row.get("due"),
                done=bool(row.get("done")),
            )
            for row in data.get("tasks", [])
        ]
        return int(data.get("next_id", len(tasks) + 1)), tasks

    def _write(self, next_id: int, tasks: list[Task]) -> None:
        """Save the whole file. The temp file lives beside the target so os.replace
        stays on one filesystem, which is what makes the swap atomic: a reader
        sees either the old file or the new one, never half of either."""
        payload = {
            "next_id": next_id,
            "tasks": [
                {"id": t.id, "text": t.text, "due": t.due, "done": t.done} for t in tasks
            ],
        }
        tmp = self.path + ".tmp"
        with open(tmp, "w", encoding="utf-8") as f:
            json.dump(payload, f, indent=2)
            f.flush()
            os.fsync(f.fileno())
        os.replace(tmp, self.path)

    # ---- TaskProvider ------------------------------------------------------

    def open_tasks(self) -> list[Task]:
        """Undone tasks: dated ones first (earliest first), then the rest by id."""
        with self._lock:
            _, tasks = self._load()
        # ISO dates sort correctly as plain strings, so no date parsing is needed here.
        dated = sorted((t for t in tasks if not t.done and t.due), key=lambda t: (t.due, t.id))
        undated = sorted((t for t in tasks if not t.done and not t.due), key=lambda t: t.id)
        return dated + undated

    def add(self, text: str, due: str | None = None) -> Task:
        """Append one open task and save it. Returns the new task."""
        with self._lock:
            next_id, tasks = self._load()
            task = Task(id=next_id, text=text, due=due)
            tasks.append(task)
            self._write(next_id + 1, tasks)
        return task

    def complete(self, text: str) -> int:
        """Mark done every open task whose text contains `text`. Returns the count."""
        needle = text.lower()
        with self._lock:
            next_id, tasks = self._load()
            hits = 0
            for task in tasks:
                if not task.done and needle in task.text.lower():
                    task.done = True
                    hits += 1
            if hits:
                self._write(next_id, tasks)
        return hits


class NotConnectedCalendar:
    """The calendar stand-in: Google Calendar needs the user's OAuth login first."""

    def connected(self) -> bool:
        return False

    def events_on(self, day: date) -> list[Event]:
        return []


# The process-wide providers, shared by the skills. None means "off".
_tasks: TaskProvider | None = None
_calendar: CalendarProvider | None = None


def set_providers(tasks: TaskProvider | None, calendar: CalendarProvider | None) -> None:
    """Set (or clear, with None) the process-wide providers."""
    global _tasks, _calendar
    _tasks = tasks
    _calendar = calendar


def get_tasks() -> TaskProvider | None:
    """The current task provider, or None if tasks are off."""
    return _tasks


def get_calendar() -> CalendarProvider | None:
    """The current calendar provider, or None (the skills treat that as not connected)."""
    return _calendar