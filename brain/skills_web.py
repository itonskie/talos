#!/usr/bin/env python3
"""The web search skill: asks the local SearXNG engine for fresh facts.

Importing this module registers the skill on skills.REGISTRY, so the brain
offers it as a tool the model can call when it needs information it does not
have (news, sports results, prices, anything after its training cutoff).
"""

import json
import os
import urllib.parse
import urllib.request

from skills import skill

SEARXNG_URL = os.environ.get("TALOS_SEARXNG_URL", "http://127.0.0.1:8888")
MAX_RESULTS = 4
SNIPPET_CHARS = 200


def search(query: str, base_url: str = SEARXNG_URL, timeout: float = 5.0) -> str:
    """Query SearXNG and return a short plain-text summary of the top results.

    Never raises: any network, HTTP or JSON error comes back as an
    "error: ..." string, so a dead search engine can't break the brain.
    """
    url = f"{base_url}/search?" + urllib.parse.urlencode({"q": query, "format": "json"})
    try:
        with urllib.request.urlopen(url, timeout=timeout) as response:
            payload = json.loads(response.read().decode("utf-8"))
    except Exception as e:
        reason = str(e) or type(e).__name__
        return f"error: web search failed ({reason})"

    lines = [f"Answer: {answer}" for answer in payload.get("answers") or []]
    for result in (payload.get("results") or [])[:MAX_RESULTS]:
        title = result.get("title", "")
        snippet = (result.get("content") or "")[:SNIPPET_CHARS]
        lines.append(f"- {title}: {snippet}")

    if not lines:
        return "No results found."
    return "\n".join(lines)


@skill()
def web_search(query: str) -> str:
    """Search the web for fresh facts, news, sports results, prices or anything after your training."""
    return search(query)