"""Honest latency + reliability stats for the wire-pod baseline.

Two rules bake the ticket's "measure honestly" objective into code:

  1. Success rate counts EVERY trial (a silent drop is a failure).
  2. Latency stats use ONLY successful trials -- a dropped utterance never got
     a reply, so it has no latency. Counting it as "very slow" would both
     double-punish it and poison the median/tail.
"""

from __future__ import annotations

from dataclasses import dataclass
    
import math


# One spoken attempt at one question.
#   latency_s: seconds from end-of-speech to reply. None == no reply (a drop).
#   outcome:   "ok"   = correct reply
#              "wrong"= a reply, but wrong intent/answer
#              "drop" = no reply at all (the reliability failure we're chasing)
@dataclass
class Trial:
    question_id: str
    latency_s: float | None
    outcome: str  # "ok" | "wrong" | "drop"


def percentile(values: list[float], p: float) -> float:
    """Return the p-th percentile (0-100) of `values`.

    TODO(human): implement this.

    `values` is a NON-empty list of latencies in seconds, already the
    successful trials only. `p` is 0-100 (we call it with 50 for the median
    and 95 for the tail).

    Design decisions you own here:
      - Which percentile method? With only ~5 samples per question, the choice
        actually moves the number. Nearest-rank (round to an existing sample)
        vs. linear interpolation between the two straddling samples give
        different answers -- pick one and know why.
      - p95 of 5 samples is basically "the worst one." Is that the honest read
        of the tail, or does it need more trials to mean anything? (Worth a note
        in the issue, not necessarily more code.)

    Return a single float. Assume `values` is non-empty (summarize guarantees it).
    """
    ordered = sorted(values)
    n = len(ordered)
    rank = math.ceil(p / 100 * n)
    index = max(0, rank -1)
    return ordered[index]


@dataclass
class Summary:
    n_trials: int
    n_ok: int
    n_wrong: int
    n_drop: int
    success_rate: float          # n_ok / n_trials, 0.0-1.0
    median_latency_s: float | None  # None if no successful trials
    p95_latency_s: float | None


def summarize(trials: list[Trial]) -> Summary:
    """Roll a list of trials into the two headline numbers.

    Success rate spans all trials; latency spans successful ones only.
    """
    n = len(trials)
    n_ok = sum(1 for t in trials if t.outcome == "ok")
    n_wrong = sum(1 for t in trials if t.outcome == "wrong")
    n_drop = sum(1 for t in trials if t.outcome == "drop")

    # Latencies from trials that actually produced a reply.
    latencies = [t.latency_s for t in trials if t.latency_s is not None]

    median = percentile(latencies, 50) if latencies else None
    p95 = percentile(latencies, 95) if latencies else None

    return Summary(
        n_trials=n,
        n_ok=n_ok,
        n_wrong=n_wrong,
        n_drop=n_drop,
        success_rate=(n_ok / n) if n else 0.0,
        median_latency_s=median,
        p95_latency_s=p95,
    )
