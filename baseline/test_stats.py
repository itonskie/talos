"""Tests for the baseline stats. Run: python -m pytest baseline/test_stats.py

These pin the two honesty rules and the percentile contract. They fail until
percentile() is implemented (the TODO(human)).
"""

from stats import Trial, percentile, summarize


def test_percentile_median_of_odd_sample():
    # Median of a 5-sample set is the middle value, however you compute it.
    assert percentile([1.0, 2.0, 3.0, 4.0, 5.0], 50) == 3.0


def test_percentile_p100_is_the_max():
    # The 100th percentile is the worst case, under any sane method.
    assert percentile([0.5, 0.9, 2.0, 0.7], 100) == 2.0


def test_percentile_p0_is_the_min():
    assert percentile([0.5, 0.9, 2.0, 0.7], 0) == 0.5


def test_drops_are_failures_but_do_not_pollute_latency():
    trials = [
        Trial("q1", 0.4, "ok"),
        Trial("q1", 0.6, "ok"),
        Trial("q1", None, "drop"),   # no reply -> counts against success rate only
        Trial("q1", 5.0, "wrong"),   # a reply, but wrong -> failure, latency still real
    ]
    s = summarize(trials)

    assert s.n_trials == 4
    assert s.n_ok == 2
    assert s.n_drop == 1
    assert s.n_wrong == 1
    # 2 correct out of 4 attempts.
    assert s.success_rate == 0.5
    # Latency stats see 0.4, 0.6, 5.0 -- NOT the drop. Median is 0.6.
    assert s.median_latency_s == 0.6


def test_all_drops_gives_no_latency():
    trials = [Trial("q1", None, "drop"), Trial("q1", None, "drop")]
    s = summarize(trials)
    assert s.success_rate == 0.0
    assert s.median_latency_s is None
    assert s.p95_latency_s is None
