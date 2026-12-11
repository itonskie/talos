#!/usr/bin/env python3
"""Benchmark the LLM response time with five spoken questions.

Run this to measure how fast the brain answers after a GPU wake.
"""

import os
import sys
import time
from app import DEFAULT_LLM_MODEL, DEFAULT_LLM_URL
from llm import LLMClient

QUESTIONS = [
    "What time is it?",
    "Tell me a joke.",
    "What's the weather?",
    "Remind me to stretch.",
    "How are you feeling?",
]


def main():
    llm_url = os.environ.get("TALOS_LLM_URL", DEFAULT_LLM_URL)
    llm_model = os.environ.get("TALOS_LLM_MODEL", DEFAULT_LLM_MODEL)

    llm = LLMClient(base_url=llm_url, model=llm_model)

    print(f"Checking LLM at {llm_url}...", flush=True)
    if not llm.is_up():
        print(f"LLM is down. Start the server or check TALOS_LLM_URL.", flush=True)
        sys.exit(1)

    print("LLM is up. Running five questions:\n", flush=True)

    times = []
    for i, question in enumerate(QUESTIONS, 1):
        start = time.time()
        try:
            reply = llm.chat(question)
            elapsed_ms = (time.time() - start) * 1000
            times.append(elapsed_ms)
            print(f"{i}. {question}", flush=True)
            print(f"   Reply: {reply[:60]}{'...' if len(reply) > 60 else ''}", flush=True)
            print(f"   Time: {elapsed_ms:.0f} ms\n", flush=True)
        except Exception as e:
            print(f"{i}. {question}", flush=True)
            print(f"   Error: {e}\n", flush=True)

    if times:
        median_ms = sorted(times)[len(times) // 2]
        print(f"Median time: {median_ms:.0f} ms", flush=True)


if __name__ == "__main__":
    main()
