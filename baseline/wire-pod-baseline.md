# wire-pod baseline — the bar Talos must beat

Captured 2026-07-13 against the locked question set (`questions.json`), robot ESN `006025c3`.

## Method (and why it changed)

The plan was a human stopwatch (`measure.py`). **wire-pod turned out too broken to trial** —
it mis-hears almost everything, fires wrong intents (including putting Vector to sleep on
garbage), and stalls 20–40 s on its LLM fallback. That un-trialable-ness is itself the finding.

So the baseline is taken from **wire-pod's own server log** instead: verbatim transcripts and
the server's own timestamps (`End of speech detected` → `request served`). This is *more* honest
than a hand stopwatch and directly comparable to what Talos will measure (end-of-speech → intent).

## Root cause (visible in the log)

The audio arrives fine every time (`Stream type: OPUS`, `End of speech detected`). The failure is
entirely downstream: **Vosk** (the small STT model wire-pod defaults to) mangles speech into random
short words, and everything cascades from that one broken step:

- garbage that spells a real word (`sleep`) → fires the wrong intent
- garbage that spells nothing (`""`) → `intent_system_noaudio` → the flat "no input" sound
- garbage that's unmatched → dumped to the LLM (`gpt-oss:20b`) → **19–36 s**, sometimes `LLM error`

## The numbers (the bar)

| Metric | wire-pod baseline |
|---|---|
| Transcription accuracy | **~1 / 7 (14%)** — only "what time is it" survived Vosk |
| Success rate (correct answer to the question asked) | **~14%** — sleeps, `noaudio` drop, LLM error all count as failures |
| Latency, knowledge/LLM path | **~19–36 s** (median ≈ 27 s of the two that completed), wrong or errored |
| Latency, direct intent match | **<1 s** — but on garbage transcripts, i.e. fast-and-wrong |

**Talos must beat: 14% success, and 20–40 s knowledge latency.** A low, well-evidenced bar — the point.

## Raw evidence — every utterance that reached the cloud

```
00:33:05  Transcribed "what time is it"  -> Perfect match intent_clock_time -> served   (<1s)   OK
00:33:31  Transcribed "said"             -> LLM path, abandoned, no answer               (~30s)  drop
00:34:04  Transcribed "that is it"       -> LLM path -> "LLM error: llm returned no response"  (~19s)  fail
00:37:05  Transcribed "sleep"            -> intent_system_sleep -> Vector sleeps          (<1s)   wrong
00:39:57  Transcribed "" (empty)         -> intent_system_noaudio (flat no-input sound)   (<1s)   drop
00:40:06  Transcribed "i miss it"        -> LLM -> "I miss it too"                         (~36s)  wrong
00:41:31  Transcribed "let the sleeps"   -> partial match intent_system_sleep -> sleeps   (<1s)   wrong
```

Engine confirmed at startup: `Initiating vosk voice processor with language en-US`.

## Note on wake word (out of scope)

Wake-word ("Hey Vector") misses never appear in this log — they never reach the cloud, because
detection is on-device (`vic-engine`). That's Phase 3/5 territory, not Phase 1. The cloud baseline
above only covers utterances the robot actually forwarded.
