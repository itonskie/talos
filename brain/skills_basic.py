#!/usr/bin/env python3
"""The basic skills: time and date, answered from the local clock.

Importing this module registers the skills on skills.REGISTRY, so the brain
offers them as tools (and can fast-path them from keywords).
"""

from datetime import datetime

from skills import skill


@skill(keywords=("what time", "the time"))
def get_time() -> str:
    """Get the current local time."""
    return datetime.now().strftime("%H:%M")


@skill(keywords=("what day", "the date", "today's date"))
def get_date() -> str:
    """Get the current local date."""
    return datetime.now().strftime("%A, %d %B %Y")