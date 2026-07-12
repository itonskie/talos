"""Stopwatch harness for the wire-pod baseline.

You are the sensor. The script can't hear Vector, so it times YOUR key presses:
say the question, hit ENTER the instant you stop speaking (starts the clock),
hit ENTER again the instant Vector replies (stops it), then mark the outcome.

  python baseline/measure.py                 # run the whole locked set
  python baseline/measure.py --resume        # keep going, appending to results

Raw trials are saved to baseline/results.json as you go, so a fumble or a
crash never loses collected data. At the end it prints the summary and the
issue-ready block to paste into #17.

Uses time.monotonic() -- a clock that only moves forward and isn't affected by
NTP/clock adjustments, which is what you want for measuring elapsed time.
"""

from __future__ import annotations

import argparse
import json
import time
from pathlib import Path

from stats import Trial, summarize

HERE = Path(__file__).parent
QUESTIONS = HERE / "questions.json"
RESULTS = HERE / "results.json"


def load_questions() -> tuple[int, list[dict]]:
    data = json.loads(QUESTIONS.read_text())
    return data["trials"], data["questions"]


def load_results() -> list[dict]:
    if RESULTS.exists():
        return json.loads(RESULTS.read_text())
    return []


def save_results(rows: list[dict]) -> None:
    RESULTS.write_text(json.dumps(rows, indent=2) + "\n")


def time_one_trial(q: dict) -> dict:
    """Run a single spoken attempt and return a result row.

    The clock spans ONLY the cloud door: end-of-command-speech -> reply.
    Waking the robot ("Hey Vector") is on-device and out of scope -- it happens
    BEFORE the clock starts, and a wake-word miss is not a failed trial, just a
    retry. Loops until you confirm the trial (so a fumble can be redone).
    """
    while True:
        print(f"\n  SAY:  {q['say']}")
        print(f"  (expect: {q['expect']})")
        print("  1. Say 'Hey Vector' and WAIT for the listening ping.")
        print("     Wake-word misses are OFF the clock -- just retry until it listens.")
        input("  2. Once it's listening, say the command. [ENTER] the instant you finish... ")
        t0 = time.monotonic()
        input("  3. [ENTER] when it replies -- OR gives the flat 'no input' sound... ")
        latency = time.monotonic() - t0

        print(f"  -> {latency:.2f}s")
        outcome = ""
        while outcome not in {"o", "w", "d", "r"}:
            outcome = input(
                "  outcome  [o]k / [w]rong / [d]rop(no reply) / [r]edo this trial: "
            ).strip().lower()

        if outcome == "r":
            print("  ...redoing this trial.\n")
            continue

        # A drop has no meaningful reply time -- discard the latency.
        latency_s = None if outcome == "d" else round(latency, 3)

        return {
            "question_id": q["id"],
            "latency_s": latency_s,
            "outcome": {"o": "ok", "w": "wrong", "d": "drop"}[outcome],
        }


def already_done(rows: list[dict]) -> set[tuple[str, int]]:
    """(question_id, nth-trial) pairs already collected, so --resume can skip them."""
    counts: dict[str, int] = {}
    done: set[tuple[str, int]] = set()
    for r in rows:
        i = counts.get(r["question_id"], 0)
        done.add((r["question_id"], i))
        counts[r["question_id"]] = i + 1
    return done


def issue_block(summary) -> str:
    def fmt(x):
        return "n/a" if x is None else f"{x:.2f}s"

    return (
        "### wire-pod baseline (locked question set, "
        f"{summary.n_trials} trials)\n\n"
        f"- **Latency median:** {fmt(summary.median_latency_s)}\n"
        f"- **Latency p95:** {fmt(summary.p95_latency_s)}\n"
        f"- **Success rate:** {summary.success_rate * 100:.0f}% "
        f"({summary.n_ok}/{summary.n_trials} correct; "
        f"{summary.n_wrong} wrong, {summary.n_drop} dropped)\n"
    )


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--resume", action="store_true", help="append to existing results")
    args = parser.parse_args()

    trials_per_q, questions = load_questions()
    rows = load_results() if args.resume else []
    done = already_done(rows) if args.resume else set()

    print("=" * 60)
    print("wire-pod baseline. Say each question to Vector as prompted.")
    print(f"{len(questions)} questions x {trials_per_q} trials.")
    print("=" * 60)

    for q in questions:
        for i in range(trials_per_q):
            if (q["id"], i) in done:
                continue
            print(f"\n[{q['id']}  trial {i + 1}/{trials_per_q}]")
            rows.append(time_one_trial(q))
            save_results(rows)  # persist after every trial

    trials = [Trial(r["question_id"], r["latency_s"], r["outcome"]) for r in rows]
    summary = summarize(trials)

    print("\n" + "=" * 60)
    print("DONE. Paste this into issue #17:\n")
    print(issue_block(summary))


if __name__ == "__main__":
    main()
