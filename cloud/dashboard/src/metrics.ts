import type { VoiceEvent, Summary } from "./types";

// percentile returns the p-th percentile (p in 0..100) of a list of numbers using
// linear interpolation between the two nearest ranks. Pre-written for you so the
// stats math isn't the thing you have to fight — median is just percentile(xs, 50).
// Returns 0 for an empty list.
export function percentile(values: number[], p: number): number {
  if (values.length === 0) return 0;
  const sorted = [...values].sort((a, b) => a - b);
  if (sorted.length === 1) return sorted[0];
  const rank = (p / 100) * (sorted.length - 1);
  const lo = Math.floor(rank);
  const hi = Math.ceil(rank);
  if (lo === hi) return sorted[lo];
  const frac = rank - lo;
  return sorted[lo] * (1 - frac) + sorted[hi] * frac;
}

// summarize collapses the whole event stream into the two headline numbers the
// dashboard reports: success rate and latency (median + p95). This is the
// measurement instrument — the number you'll read the "we beat wire-pod" claim off.
//
// TODO(human): implement this.
//
// You are deciding two things, and they're genuine design calls, not busywork:
//
//   1. What counts as SUCCESS? An event's `stage` field tells you how far the
//      pipeline got. "reply" means the robot spoke an answer. The others
//      ("no_speech", "stt_error", "llm_error", "send_error", "no_llm") each fell
//      short in a different way. The phase measures success rate as "correct intent
//      / total, counting silent drops as failures" — so a dropped utterance MUST
//      count against you here, not be ignored.
//
//   2. Which events feed the LATENCY percentiles? Only successful ones? Or every
//      utterance? (A 200ms failure and a 3s success are very different signals.)
//
// TS syntax you'll want (Python analogue in parens):
//   events.filter(e => e.stage === "reply")        // list comprehension w/ condition
//   arr.map(e => e.totalMillis)                     // [e.totalMillis for e in arr]
//   arr.length                                       // len(arr)
//   percentile(nums, 50)  // median      percentile(nums, 95)  // p95
//
// Return a Summary: { successRate (0..1), medianMs, p95Ms, total }.
export function summarize(events: VoiceEvent[]): Summary {
  // Empty case handled first so there's no divide-by-zero below.
  if (events.length === 0) return { successRate: 0, medianMs: 0, p95Ms: 0, total: 0 };

  // Decision 1 — success = the robot actually spoke an answer ("reply"). Every
  // other stage fell short in some way, and a silent drop (no_speech / *_error)
  // counts against us, exactly as the phase defines the metric. So the rate is
  // "answers / everything we heard."
  const answered = events.filter((e) => e.stage === "reply");
  const successRate = answered.length / events.length;

  // Decision 2 — measure latency over SUCCESSFUL replies only. The headline number
  // is "when Talos answers, how fast?" A failure that bailed at 200ms isn't an
  // answer-latency sample; folding it in would flatter the median with fast
  // non-answers. Measuring only real answers keeps the "beat wire-pod on latency"
  // claim apples-to-apples (time-to-a-real-answer vs time-to-a-real-answer).
  const latencies = answered.map((e) => e.totalMillis);

  return {
    successRate,
    medianMs: percentile(latencies, 50),
    p95Ms: percentile(latencies, 95),
    total: events.length,
  };
}
