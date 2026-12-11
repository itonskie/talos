#!/usr/bin/env python3
"""Client for the Talos LLM and GPU switch.

Talks to an OpenAI-compatible chat API (Qwen4 on the home server) and to a GPU
mode switch that wakes the model when it's sleeping. Both can fail, so every
failure surfaces as LLMError — one exception type the brain can catch.
"""

import json
import urllib.request


class LLMError(Exception):
    """Any failure talking to the LLM or the GPU switch."""


class LLMClient:
    def __init__(self, base_url: str, model: str, timeout: float = 30.0,
                 max_tokens: int = 200):
        self.base_url = base_url.rstrip("/")
        self.model = model
        self.timeout = timeout
        self.max_tokens = max_tokens

    def chat(self, prompt: str) -> str:
        """Send a chat request and return the model's reply."""
        message = self.chat_messages([{"role": "user", "content": prompt}])
        content = (message.get("content") or "").strip()
        if not content:
            raise LLMError("LLM returned empty content")
        return content

    def chat_messages(self, messages: list[dict], tools: list[dict] | None = None) -> dict:
        """Send a chat request with explicit messages and optional tools.

        Returns the model's message dict, which may hold "content" and/or
        "tool_calls". Empty content is allowed when the model answered with a
        tool call. Same LLMError rules as chat().
        """
        url = f"{self.base_url}/chat/completions"
        payload = {
            "model": self.model,
            "max_tokens": self.max_tokens,
            "reasoning_effort": "none",
            "messages": messages
        }
        if tools is not None:
            payload["tools"] = tools

        try:
            data = json.dumps(payload).encode("utf-8")
            req = urllib.request.Request(
                url,
                data=data,
                headers={"Content-Type": "application/json"}
            )
            with urllib.request.urlopen(req, timeout=self.timeout) as resp:
                if resp.status != 200:
                    raise LLMError(f"LLM returned status {resp.status}")

                body = json.loads(resp.read())
                message = body["choices"][0]["message"]
                content = (message.get("content") or "").strip()
                if not content and not message.get("tool_calls"):
                    raise LLMError("LLM returned empty content")
                return message

        except LLMError:
            raise
        except Exception as e:
            raise LLMError(f"chat failed: {e}") from e

    def is_up(self) -> bool:
        """Check if the LLM server is reachable. Never raises."""
        try:
            url = f"{self.base_url}/models"
            req = urllib.request.Request(url)
            with urllib.request.urlopen(req, timeout=2.0) as resp:
                return resp.status == 200
        except Exception:
            return False


class GPUWaker:
    def __init__(self, mode_url: str, api_key: str | None, mode: str = "qwen4",
                 variant: str = "base", timeout: float = 300.0):
        self.mode_url = mode_url
        self.api_key = api_key
        self.mode = mode
        self.variant = variant
        self.timeout = timeout

    def wake(self) -> None:
        """Wake the GPU. Raises LLMError on any failure."""
        try:
            payload = {"mode": self.mode, "variant": self.variant}
            data = json.dumps(payload).encode("utf-8")

            headers = {"Content-Type": "application/json"}
            if self.api_key:
                headers["Authorization"] = f"Bearer {self.api_key}"

            req = urllib.request.Request(self.mode_url, data=data, headers=headers)
            with urllib.request.urlopen(req, timeout=self.timeout) as resp:
                if resp.status != 200:
                    raise LLMError(f"GPU switch returned status {resp.status}")

                body = json.loads(resp.read())
                if not body.get("ok"):
                    raise LLMError(f"GPU switch reported ok=false: {body}")

        except Exception as e:
            if isinstance(e, LLMError):
                raise
            raise LLMError(f"wake failed: {e}") from e
