#!/usr/bin/env python3
"""The agent loop: let the model pick and run skills, with a keyword fast-path.

Two ways a question gets answered:

1. Fast path — the question contains a skill's keywords (e.g. "what time").
   The skill runs right away; the model only phrases the spoken answer.
2. Tool loop — the model chooses a tool itself. We send the question plus the
   skill schemas, run whatever tool calls come back, feed the results in, and
   repeat until the model replies with plain text (or max_steps runs out).
"""

import json
from datetime import datetime

from skills import Registry

TOOL_RULES = ("You can call tools. Use a tool whenever the question needs live or personal "
              "information such as the time, the date or fresh facts. Never guess the time or date.")

ASKED_MARKER = "User asked:"
ANSWER_MARKER = "Your spoken answer:"


def extract_transcript(prompt: str) -> str:
    """Pull the user's question out of the prompt the cloud builds.

    The text sits between "User asked:" and the next blank line or
    "Your spoken answer:". Without the marker, the whole prompt is the text.
    """
    start = prompt.find(ASKED_MARKER)
    if start == -1:
        return prompt.strip()

    rest = prompt[start + len(ASKED_MARKER):]
    end = len(rest)
    blank = rest.find("\n\n")
    if blank != -1:
        end = min(end, blank)
    answer = rest.find(ANSWER_MARKER)
    if answer != -1:
        end = min(end, answer)
    return rest[:end].strip()


def run_agent(llm, prompt: str, registry: Registry, max_steps: int = 4, context: str = "") -> str:
    """Answer a prompt, running skills as the question needs them. LLMError propagates (the handler turns it into a 502)."""
    # The model has no clock: without today's date it searched "2024", "2025", "2026"
    # in turn for "the last race" and ran out of steps.
    system_content = f"{TOOL_RULES} Today is {datetime.now():%A %d %B %Y, %H:%M}."
    if context:
        system_content += "\n\n" + context
    messages = [
        {"role": "system", "content": system_content},
        {"role": "user", "content": prompt},
    ]

    # Fast path: a keyword match means we already know which skill to run.
    fast = registry.match_keywords(extract_transcript(prompt))
    if fast is not None:
        result = registry.run(fast.name, {})
        print(f"brain: skill {fast.name}({{}}) -> {result[:60]}", flush=True)
        messages.append({
            "role": "assistant",
            "content": None,
            "tool_calls": [{
                "id": "fastpath",
                "type": "function",
                "function": {"name": fast.name, "arguments": "{}"},
            }],
        })
        messages.append({"role": "tool", "tool_call_id": "fastpath", "content": result})
        return (llm.chat_messages(messages)["content"] or "").strip()

    for _ in range(max_steps):
        msg = llm.chat_messages(messages, registry.openai_tools())
        tool_calls = msg.get("tool_calls")
        if not tool_calls:
            return (msg.get("content") or "").strip()

        messages.append(msg)
        for call in tool_calls:
            function = call["function"]
            name = function["name"]
            raw_args = function.get("arguments") or ""
            try:
                args = json.loads(raw_args) if raw_args else {}
            except json.JSONDecodeError:
                result = "error: bad arguments"
            else:
                result = registry.run(name, args)
            print(f"brain: skill {name}({raw_args}) -> {result[:60]}", flush=True)
            messages.append({
                "role": "tool",
                "tool_call_id": call["id"],
                "content": result,
            })

    # Out of steps: ask once more WITHOUT tools, so the model must answer from the
    # tool results it already has instead of searching again.
    final = llm.chat_messages(messages)
    return (final.get("content") or "").strip() or "Sorry, I got stuck on that one."
