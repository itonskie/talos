package main

import (
	"testing"
	"time"
)

// TestStageTimer drives the timer with a fixed clock so stage durations are exact,
// not wall-clock-flaky. Each mark records the gap since the previous mark, and total
// is their sum.
func TestStageTimer(t *testing.T) {
	base := time.Unix(0, 0)
	tm := newStageTimer(base)
	tm.mark("decode", base.Add(10*time.Millisecond))
	tm.mark("stt", base.Add(360*time.Millisecond))  // +350ms
	tm.mark("llm", base.Add(1360*time.Millisecond))  // +1000ms
	tm.mark("send", base.Add(1362*time.Millisecond)) // +2ms

	if got, want := tm.marks[0].dur, 10*time.Millisecond; got != want {
		t.Errorf("decode dur = %v, want %v", got, want)
	}
	if got, want := tm.marks[2].dur, 1000*time.Millisecond; got != want {
		t.Errorf("llm dur = %v, want %v", got, want)
	}
	if got, want := tm.total(), 1362*time.Millisecond; got != want {
		t.Errorf("total = %v, want %v", got, want)
	}
}
