#!/usr/bin/env python3
"""Talos brain — the Python "mind" the Go cloud calls into.

The brain now answers with a real local LLM (Qwen4 on the home server) instead of a stub.
If the LLM server is down, it starts a GPU wake in the background and returns a "one moment"
reply. The brain listens for HTTP POSTs from the Go cloud and routes them to the LLM.

    Go cloud  --(HTTP POST /generate, JSON)-->  here  --(LLM API)-->  Qwen4  --(reply)-->  cloud speaks it

Run it:  python3 app.py        (listens on 127.0.0.1:5005)
Zero dependencies — Python standard library only, nothing to pip install.
"""

from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
import threading
import time
from agent import run_agent, extract_transcript
from llm import LLMClient, GPUWaker, LLMError
from skills import REGISTRY
import memory
import providers
import skills_basic  # registers the basic skills on REGISTRY (import side effect)
import skills_web  # registers web_search
import skills_memory  # registers remember / forget / search_past_chats
import skills_morning  # registers morning_orientation / add_task / complete_task

# When the LLM is down and we're waking the GPU, return this short reply instead of waiting.
WAKING_REPLY = "One moment, my brain is waking up. Ask me again in a minute."

HOST = "127.0.0.1"
PORT = 5005

# Defaults match the home server; deploy/compose.yaml sets the same values explicitly.
DEFAULT_LLM_URL = "http://127.0.0.1:8092/v1"
DEFAULT_LLM_MODEL = "qwen4-35b-a3b-ud-iq4_xs"


class Brain:
    """Routes requests to the LLM or starts a GPU wake if it's down."""

    def __init__(self, llm: LLMClient, waker: GPUWaker, memory=None):
        self.llm = llm
        self.waker = waker
        self.memory = memory
        self._waking = False
        self._wake_lock = threading.Lock()

    def answer(self, prompt: str) -> str:
        """Return the agent's answer, or a waking message if the LLM is down."""
        if self.llm.is_up():
            # 2 tool rounds (~1.5 s each) + the forced final answer keeps a web question
            # near the ~4 s tool-path budget; 4 rounds measured 7.3 s.
            transcript = extract_transcript(prompt)
            context = self.memory.context() if self.memory else ""
            reply = run_agent(self.llm, prompt, REGISTRY, max_steps=2, context=context)
            if self.memory and reply:
                self.memory.add_turn(transcript, reply)
            return reply

        self._start_wake()
        return WAKING_REPLY

    def _start_wake(self):
        """Start the GPU wake in a daemon thread if one isn't already running."""
        with self._wake_lock:
            if self._waking:
                return

            self._waking = True

            def do_wake():
                try:
                    self.waker.wake()
                except LLMError as e:
                    print(f"GPU wake failed: {e}", flush=True)
                finally:
                    with self._wake_lock:
                        self._waking = False

            thread = threading.Thread(target=do_wake, daemon=True)
            thread.start()


def build_brain_from_env() -> Brain:
    """Read environment variables and build a Brain instance."""
    llm_url = os.environ.get("TALOS_LLM_URL", DEFAULT_LLM_URL)
    llm_model = os.environ.get("TALOS_LLM_MODEL", DEFAULT_LLM_MODEL)
    gpu_mode_url = os.environ.get("TALOS_GPU_MODE_URL", "http://127.0.0.1:8097/mode")
    gpu_key_file = os.environ.get("TALOS_GPU_KEY_FILE", "/run/secrets/gpu-key")
    memory_db = os.environ.get("TALOS_MEMORY_DB", "memory.db")
    person_id = os.environ.get("TALOS_PERSON_ID", "owner")

    # Read the GPU API key if the file exists.
    api_key = None
    try:
        with open(gpu_key_file, "r") as f:
            api_key = f.read().strip()
    except FileNotFoundError:
        pass

    llm = LLMClient(base_url=llm_url, model=llm_model)
    waker = GPUWaker(mode_url=gpu_mode_url, api_key=api_key)
    store = memory.MemoryStore(memory_db, person_id)
    memory.set_store(store)

    # The morning skills read these. The calendar is a stub until the user signs in.
    tasks_file = os.environ.get("TALOS_TASKS_FILE", "tasks.json")
    providers.set_providers(
        providers.LocalFileTaskProvider(tasks_file),
        providers.NotConnectedCalendar(),
    )

    return Brain(llm=llm, waker=waker, memory=store)


class BrainHandler(BaseHTTPRequestHandler):
    """Handles POST /generate: read the prompt, ask the brain, return JSON."""

    def do_POST(self):
        if self.path != "/generate":
            self._send_json(404, {"error": f"unknown path {self.path}"})
            return

        length = int(self.headers.get("Content-Length", 0))
        raw = self.rfile.read(length) if length else b"{}"
        try:
            body = json.loads(raw)
        except json.JSONDecodeError:
            self._send_json(400, {"error": "body is not valid JSON"})
            return

        prompt = body.get("prompt", "")
        # Log the hop so you can watch it in the terminal while the robot talks.
        print(f"brain: received prompt ({len(prompt)} chars)", flush=True)

        start = time.time()
        try:
            reply = self.server.brain.answer(prompt)
            elapsed_ms = (time.time() - start) * 1000
            print(f"brain: answered in {elapsed_ms:.0f} ms", flush=True)
            self._send_json(200, {"reply": reply})
        except LLMError as e:
            print(f"brain: LLM error: {e}", flush=True)
            self._send_json(502, {"error": str(e)})

    def _send_json(self, status, payload):
        data = json.dumps(payload).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    # Quiet the default per-request stderr logging; we print our own line above.
    def log_message(self, fmt, *args):
        pass


def main():
    server = ThreadingHTTPServer((HOST, PORT), BrainHandler)
    server.brain = build_brain_from_env()
    llm_url, llm_model = server.brain.llm.base_url, server.brain.llm.model
    print(f"talos brain: listening on http://{HOST}:{PORT} (POST /generate)", flush=True)
    print(f"talos brain: using {llm_model} at {llm_url}", flush=True)

    try:
        server.serve_forever()
    except KeyboardInterrupt:
        print("\ntalos brain: shutting down", flush=True)
    finally:
        server.server_close()


if __name__ == "__main__":
    main()
