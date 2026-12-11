#!/usr/bin/env python3
"""The morning skills: today's calendar and to-do list, as plain text to speak.

Importing this module registers the skills on skills.REGISTRY. Everything comes
from providers.get_tasks() / get_calendar(); if the task provider is None, tasks
are off and the skill returns an error. A missing calendar provider (or one that
reports itself disconnected) just reads as "not connected yet".
"""

from datetime import date, timedelta

import providers
from skills import skill

MAX_TASKS = 7         # longest to-do list the orientation prints in full


def _due_phrase(due: str | None, today: date) -> str:
    """How a due date reads out loud: "(due today)", "(overdue since ...)" and so on.

    Returns "" when there is no usable due date, so the caller can skip the suffix.
    """
    if not due:
        return ""
    try:
        day = date.fromisoformat(due)
    except ValueError:
        return ""
    if day == today:
        return " (due today)"
    if day == today + timedelta(days=1):
        return " (due tomorrow)"
    if day < today:
        return f" (overdue since {due})"
    return f" (due {due})"


def _calendar_lines(calendar: providers.CalendarProvider | None, today: date) -> list[str]:
    """The "Calendar:" part of the orientation: a status line, or today's events."""
    if calendar is None or not calendar.connected():
        return ["Calendar: not connected yet."]
    events = calendar.events_on(today)
    if not events:
        return ["Calendar: no events today."]
    return ["Calendar:"] + [f"- {event.start} {event.title}" for event in events]


def _task_lines(tasks: list[providers.Task], today: date) -> list[str]:
    """The "Open tasks" part: a count line, up to MAX_TASKS tasks, then a remainder line."""
    if not tasks:
        return ["Open tasks: none."]
    lines = [f"Open tasks ({len(tasks)}):"]
    for task in tasks[:MAX_TASKS]:
        lines.append(f"- {task.text}{_due_phrase(task.due, today)}")
    if len(tasks) > MAX_TASKS:
        lines.append(f"...and {len(tasks) - MAX_TASKS} more.")
    return lines


@skill(keywords=("my morning", "my day", "morning look", "what's on today"))
def morning_orientation() -> str:
    """Summarize the user's day: today's calendar events and open tasks."""
    task_provider = providers.get_tasks()
    if task_provider is None:
        return "error: tasks are off"
    today = date.today()
    lines = [f"Today is {today.strftime('%A %d %B %Y')}."]
    lines += _calendar_lines(providers.get_calendar(), today)
    lines += _task_lines(task_provider.open_tasks(), today)
    return "\n".join(lines)


@skill()
def add_task(text: str, due: str = "") -> str:
    """Add a task to the user's to-do list. due is an optional date as YYYY-MM-DD."""
    task_provider = providers.get_tasks()
    if task_provider is None:
        return "error: tasks are off"
    parsed_due = None
    if due:
        try:
            # Re-format through date so the saved value is always plain YYYY-MM-DD.
            parsed_due = date.fromisoformat(due).isoformat()
        except ValueError:
            parsed_due = None
    task = task_provider.add(text, parsed_due)
    if task.due:
        return f"added: {task.text} (due {task.due})"
    return f"added: {task.text}"


@skill()
def complete_task(text: str) -> str:
    """Mark a task on the user's to-do list as done."""
    task_provider = providers.get_tasks()
    if task_provider is None:
        return "error: tasks are off"
    count = task_provider.complete(text)
    if count == 0:
        return f'no open task matches "{text}"'
    return f"done: {count} task(s)"