package main

import (
	"fmt"
	"strings"
	"time"
)

// stageTimer records how long each stage of the voice pipeline takes, so our
// end-to-end latency is attributable per-stage (decode / STT / LLM / send) instead
// of one opaque number. Phase 1's whole point is beating wire-pod on responsiveness,
// and you can't cut what you can't see. The dashboard (a later ticket) reads these
// same marks; for now we log the summary.
//
// Usage: t := newStageTimer(); ... work ...; t.mark("decode"); ... ; t.mark("stt").
// Each mark records the time since the previous mark, so call them at stage
// boundaries in order.
type stageTimer struct {
	last  time.Time    // when the previous stage ended (start, for the first mark)
	marks []stageMark  // one entry per completed stage, in order
}

// stageMark is one stage's name and how long it took.
type stageMark struct {
	name string
	dur  time.Duration
}

// newStageTimer starts the clock. now is passed in (rather than read inside) so
// tests can drive timing deterministically without a real wall clock.
func newStageTimer(now time.Time) *stageTimer {
	return &stageTimer{last: now}
}

// mark records the elapsed time from the previous mark (or start) to now under the
// given stage name, and advances the clock.
func (t *stageTimer) mark(name string, now time.Time) {
	t.marks = append(t.marks, stageMark{name: name, dur: now.Sub(t.last)})
	t.last = now
}

// total is the sum of every recorded stage — the end-to-end pipeline time.
func (t *stageTimer) total() time.Duration {
	var sum time.Duration
	for _, m := range t.marks {
		sum += m.dur
	}
	return sum
}

// stagesMillis renders the per-stage durations as a name->milliseconds map, the
// shape the dashboard event carries. Stages that never ran are simply absent (the
// pipeline stopped early), so the dashboard never sees a fake 0.
func (t *stageTimer) stagesMillis() map[string]int64 {
	out := make(map[string]int64, len(t.marks))
	for _, m := range t.marks {
		out[m.name] = m.dur.Milliseconds()
	}
	return out
}

// totalMillis is total() in whole milliseconds — the headline latency number.
func (t *stageTimer) totalMillis() int64 {
	return t.total().Milliseconds()
}

// summary renders the per-stage breakdown for a log line, e.g.
// "decode=12ms stt=340ms llm=1.2s send=1ms total=1.55s".
func (t *stageTimer) summary() string {
	var b strings.Builder
	for _, m := range t.marks {
		fmt.Fprintf(&b, "%s=%s ", m.name, m.dur.Round(time.Millisecond))
	}
	fmt.Fprintf(&b, "total=%s", t.total().Round(time.Millisecond))
	return b.String()
}
