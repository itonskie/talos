#!/usr/bin/env python3
"""Cross-conversation memory for the Talos brain: a facts notepad and a turn archive.

Two layers, no embeddings — just SQLite (standard library only):

1. **Facts notepad** — a short list of lasting facts about the user (a name, a
   preference, an appointment) that goes into every prompt.
2. **Turn archive** — every exchange (question + answer), indexed with SQLite
   FTS5 (the built-in full-text search extension) so the brain can find an old
   conversation when asked ("what did we talk about yesterday?").

One SQLite file, every row keyed by ``person_id`` so several users can share the
database. The HTTP server is threaded, so every database call takes a lock.
"""

import re
import sqlite3
import threading
import time

FACT_CAP = 50          # max facts per person in the notepad
RECENT_TURNS = 4       # past exchanges put into each prompt

_SCHEMA = """
CREATE TABLE IF NOT EXISTS facts (
    id INTEGER PRIMARY KEY,
    person_id TEXT NOT NULL,
    text TEXT NOT NULL,
    created REAL NOT NULL
);
CREATE TABLE IF NOT EXISTS turns (
    id INTEGER PRIMARY KEY,
    person_id TEXT NOT NULL,
    ts REAL NOT NULL,
    question TEXT NOT NULL,
    answer TEXT NOT NULL
);
CREATE VIRTUAL TABLE IF NOT EXISTS turns_fts USING fts5(
    question, answer, content='turns', content_rowid='id'
);
CREATE TRIGGER IF NOT EXISTS turns_fts_insert AFTER INSERT ON turns BEGIN
    INSERT INTO turns_fts(rowid, question, answer)
    VALUES (new.id, new.question, new.answer);
END;
"""

# Letters and digits only — punctuation (like the apostrophe in "what's") is
# dropped, so it can never break the FTS5 MATCH syntax.
_WORD = re.compile(r"[A-Za-z0-9]+")


class MemoryStore:
    """Facts notepad + turn archive for one person, stored in one SQLite file."""

    def __init__(self, path: str, person_id: str):
        self.person_id = person_id
        self._lock = threading.Lock()
        # check_same_thread=False: the HTTP server is threaded, and we serialize
        # every DB call with self._lock ourselves.
        self._db = sqlite3.connect(path, check_same_thread=False)
        with self._lock:
            self._db.executescript(_SCHEMA)
            self._db.commit()

    # ---- facts notepad ----------------------------------------------------

    def add_fact(self, text: str) -> str:
        """Save one lasting fact. Returns a short status string for the model."""
        text = text.strip()
        if not text:
            return "error: empty fact"
        with self._lock:
            dup = self._db.execute(
                "SELECT 1 FROM facts WHERE person_id = ? AND lower(text) = lower(?)",
                (self.person_id, text),
            ).fetchone()
            if dup:
                return "already known"
            # Make room: if the cap is reached, drop the oldest facts first.
            count = self._db.execute(
                "SELECT COUNT(*) FROM facts WHERE person_id = ?",
                (self.person_id,),
            ).fetchone()[0]
            if count >= FACT_CAP:
                self._db.execute(
                    "DELETE FROM facts WHERE id IN "
                    "(SELECT id FROM facts WHERE person_id = ? ORDER BY id LIMIT ?)",
                    (self.person_id, count - FACT_CAP + 1),
                )
            self._db.execute(
                "INSERT INTO facts (person_id, text, created) VALUES (?, ?, ?)",
                (self.person_id, text, time.time()),
            )
            self._db.commit()
        return "remembered"

    def forget_fact(self, text: str) -> str:
        """Delete every fact whose text contains `text` (case-insensitive)."""
        with self._lock:
            rows = self._db.execute(
                "SELECT id, text FROM facts WHERE person_id = ?",
                (self.person_id,),
            ).fetchall()
            needle = text.lower()
            doomed = [row[0] for row in rows if needle in row[1].lower()]
            for row_id in doomed:
                self._db.execute("DELETE FROM facts WHERE id = ?", (row_id,))
            if doomed:
                self._db.commit()
        return f"forgot {len(doomed)} fact(s)"

    def facts(self) -> list[str]:
        """All known facts for this person, oldest first."""
        with self._lock:
            rows = self._db.execute(
                "SELECT text FROM facts WHERE person_id = ? ORDER BY id",
                (self.person_id,),
            ).fetchall()
        return [row[0] for row in rows]

    # ---- turn archive -----------------------------------------------------

    def add_turn(self, question: str, answer: str, ts: float | None = None) -> None:
        """Archive one exchange. The trigger keeps turns_fts in sync."""
        if ts is None:
            ts = time.time()
        with self._lock:
            self._db.execute(
                "INSERT INTO turns (person_id, ts, question, answer) VALUES (?, ?, ?, ?)",
                (self.person_id, ts, question, answer),
            )
            self._db.commit()

    def recent_turns(self, n: int = RECENT_TURNS) -> list[tuple[str, str]]:
        """The last n exchanges as (question, answer) pairs, oldest first."""
        with self._lock:
            rows = self._db.execute(
                "SELECT question, answer FROM turns WHERE person_id = ? "
                "ORDER BY id DESC LIMIT ?",
                (self.person_id, n),
            ).fetchall()
        return list(reversed(rows))

    def search(self, query: str, limit: int = 5) -> list[tuple[float, str, str]]:
        """FTS5 keyword search over this person's archived turns.

        Returns (ts, question, answer) triples, best rank first (the float is the
        turn's timestamp so the skill can print its date). The MATCH string is
        built from the query's words (letters/digits only) joined with " OR ", so
        punctuation can never cause an FTS syntax error.
        """
        words = _WORD.findall(query)
        if not words:
            return []
        # Quote each word: bare upper-case AND / OR / NOT would be FTS5 operators.
        match = " OR ".join(f'"{w}"' for w in words)
        with self._lock:
            rows = self._db.execute(
                "SELECT t.ts, t.question, t.answer FROM turns_fts f "
                "JOIN turns t ON t.id = f.rowid "
                "WHERE turns_fts MATCH ? AND t.person_id = ? "
                "ORDER BY f.rank LIMIT ?",
                (match, self.person_id, limit),
            ).fetchall()
        return [(ts, question, answer) for ts, question, answer in rows]

    # ---- prompt context ---------------------------------------------------

    def context(self) -> str:
        """Text for the system message: known facts, then recent conversation.

        Empty parts are left out; if there is nothing at all, returns "".
        """
        parts: list[str] = []
        facts = self.facts()
        if facts:
            lines = ["Known facts about the user:"]
            lines += [f"- {fact}" for fact in facts]
            parts.append("\n".join(lines))
        turns = self.recent_turns()
        if turns:
            lines = ["Recent conversation:"]
            for question, answer in turns:
                lines.append(f"User: {question}")
                lines.append(f"You: {answer}")
            parts.append("\n".join(lines))
        return "\n\n".join(parts)


# The process-wide store, shared by the skills. None means memory is off.
_store: MemoryStore | None = None


def set_store(store: MemoryStore | None) -> None:
    """Set (or clear, with None) the process-wide store."""
    global _store
    _store = store


def get_store() -> MemoryStore | None:
    """The current store, or None if memory is off."""
    return _store