#!/usr/bin/env python3
"""Skill registry — plain Python functions the brain can call as tools.

A "skill" is a function with a docstring and type hints. The @skill decorator
turns it into a Skill record: a JSON schema the model can read (so it knows
what arguments to pass) plus keywords for a fast-path that skips the model's
tool-choice step entirely. The registry also exports the same skills in OpenAI
tool format and MCP format (the Model Context Protocol — a common way to
describe tools to AI apps), so the brain can offer them to either consumer.

Usage:

    from skills import skill

    @skill(keywords=("what time", "the time"))
    def get_time() -> str:
        '''Get the current local time.'''
        return datetime.now().strftime("%H:%M")
"""

import inspect
from dataclasses import dataclass
from typing import Callable

# Maps Python type hints to JSON schema types (what the tool API expects).
TYPE_MAP = {str: "string", int: "integer", float: "number", bool: "boolean"}


@dataclass
class Skill:
    name: str
    description: str
    func: Callable[..., str]
    parameters: dict          # JSON schema: {"type":"object","properties":{...},"required":[...]}
    keywords: tuple[str, ...]


class Registry:
    """Holds the skills and hands them to the model in tool formats."""

    def __init__(self):
        self.skills: dict[str, Skill] = {}

    def skill(self, keywords: tuple[str, ...] = ()):
        """Decorator: register the function below it as a skill."""
        def decorator(func):
            skill = Skill(
                name=func.__name__,
                description=_first_doc_line(func),
                func=func,
                parameters=_build_parameters(func),
                keywords=keywords,
            )
            self.skills[skill.name] = skill
            return func
        return decorator

    def openai_tools(self) -> list[dict]:
        """Skills in the OpenAI tool-call format the chat API expects."""
        return [
            {
                "type": "function",
                "function": {
                    "name": s.name,
                    "description": s.description,
                    "parameters": s.parameters,
                },
            }
            for s in self.skills.values()
        ]

    def mcp_tools(self) -> list[dict]:
        """Skills in the MCP tool format (name/description/inputSchema)."""
        return [
            {
                "name": s.name,
                "description": s.description,
                "inputSchema": s.parameters,
            }
            for s in self.skills.values()
        ]

    def run(self, name: str, args: dict) -> str:
        """Run a skill by name. Never raises: failures come back as "error: ..."."""
        skill = self.skills.get(name)
        if skill is None:
            return f"error: unknown skill {name}"
        try:
            return skill.func(**args)
        except Exception as e:
            return f"error: {e}"

    def match_keywords(self, text: str) -> Skill | None:
        """First skill whose keyword appears in the text (case-insensitive).

        Skips skills with required parameters — the fast path can only call
        skills that need no arguments.
        """
        lowered = text.lower()
        for skill in self.skills.values():
            if skill.parameters["required"]:
                continue
            for keyword in skill.keywords:
                if keyword.lower() in lowered:
                    return skill
        return None


def _first_doc_line(func) -> str:
    """The docstring's first line, or an empty string if there is no docstring."""
    doc = inspect.getdoc(func)
    if not doc:
        return ""
    return doc.splitlines()[0].strip()


def _build_parameters(func) -> dict:
    """Build a JSON schema for the function's parameters from its type hints."""
    properties = {}
    required = []
    for name, param in inspect.signature(func).parameters.items():
        properties[name] = {"type": TYPE_MAP.get(param.annotation, "string")}
        if param.default is inspect.Parameter.empty:
            required.append(name)
    return {"type": "object", "properties": properties, "required": required}


REGISTRY = Registry()
skill = REGISTRY.skill