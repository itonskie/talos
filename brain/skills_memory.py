#!/usr/bin/env python3
"""The memory skills: remember, forget, and search past conversations.

Importing this module registers the skills on skills.REGISTRY. All three read
the process-wide store (memory.get_store()); if it is None, memory is off and
the skill returns an error instead of touching the database.
"""

from datetime import datetime

import memory
from skills import skill


@skill()
def remember(fact: str) -> str:
    """Save a lasting fact about the user, such as a preference, a name or an appointment."""
    store = memory.get_store()
    if store is None:
        return "error: memory is off"
    return store.add_fact(fact)


@skill()
def forget(fact: str) -> str:
    """Forget a saved fact about the user."""
    store = memory.get_store()
    if store is None:
        return "error: memory is off"
    return store.forget_fact(fact)


@skill()
def search_past_chats(query: str) -> str:
    """Search earlier conversations with the user, for questions like 'what did we talk about yesterday?'."""
    store = memory.get_store()
    if store is None:
        return "error: memory is off"
    hits = store.search(query, limit=5)
    if not hits:
        return "No earlier conversation found."
    lines = []
    for ts, question, answer in hits:
        when = datetime.fromtimestamp(ts).strftime("%Y-%m-%d %H:%M")
        lines.append(f"{when} User: {question} / You: {answer}")
    return "\n".join(lines)