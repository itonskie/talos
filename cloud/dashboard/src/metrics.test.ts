import { describe, it, expect } from "vitest";
import { percentile, summarize } from "./metrics";
import type { VoiceEvent } from "./types";

// A tiny event builder so the tests read as data, not boilerplate. Only the fields
// the metrics care about matter; the rest get harmless defaults.
function ev(stage: VoiceEvent["stage"], totalMillis: number): VoiceEvent {
  return {
    seq: 0,
    unixMillis: 0,
    deviceId: "test",
    transcript: stage === "reply" ? "hello" : "",
    answer: stage === "reply" ? "hi there" : "",
    stages: {},
    totalMillis,
    stage,
    err: "",
  };
}

describe("percentile (pre-written)", () => {
  it("returns 0 for empty input", () => {
    expect(percentile([], 50)).toBe(0);
  });
  it("computes median of an odd-length list", () => {
    expect(percentile([10, 30, 20], 50)).toBe(20);
  });
  it("computes p95 near the top of the range", () => {
    const xs = Array.from({ length: 100 }, (_, i) => i + 1); // 1..100
    expect(percentile(xs, 95)).toBeCloseTo(95.05, 1);
  });
});

describe("summarize (your TODO)", () => {
  it("returns all zeros for an empty stream", () => {
    expect(summarize([])).toEqual({ successRate: 0, medianMs: 0, p95Ms: 0, total: 0 });
  });

  it("counts silent drops and errors against the success rate", () => {
    const events = [
      ev("reply", 800),
      ev("reply", 1200),
      ev("no_speech", 300), // a drop — must count as a failure
      ev("stt_error", 500), // a failure
    ];
    const s = summarize(events);
    expect(s.total).toBe(4);
    // 2 of 4 utterances actually produced a spoken answer.
    expect(s.successRate).toBeCloseTo(0.5, 5);
  });

  it("reports a latency median in milliseconds", () => {
    const events = [ev("reply", 600), ev("reply", 800), ev("reply", 1000)];
    // Whatever set you choose to measure, three clean successes at 600/800/1000
    // have a median of 800.
    expect(summarize(events).medianMs).toBe(800);
  });
});
