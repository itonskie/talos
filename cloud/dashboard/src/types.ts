// VoiceEvent mirrors the Go struct of the same name (events.go). One finished
// utterance as the server pushes it over the WebSocket. Field names match the Go
// `json:"..."` tags exactly — if you rename one here, rename it there too.
export interface VoiceEvent {
  seq: number; // monotonic per-utterance counter (a gap = a dropped event)
  unixMillis: number; // when the utterance finished (ms since epoch)
  deviceId: string; // which robot spoke (its ESN)
  transcript: string; // what Whisper heard ("" if VAD gated it as silence)
  answer: string; // the LLM's spoken reply ("" if we never got that far)
  stages: Record<string, number>; // per-stage latency in ms: decode/stt/llm/send
  totalMillis: number; // end-of-speech -> reply, the headline latency
  // How far the pipeline got. "reply" is a full success; the rest are the ways an
  // utterance can fall short — including a silent drop, the reliability failure the
  // phase exists to kill.
  stage: "reply" | "no_speech" | "no_llm" | "stt_error" | "llm_error" | "send_error";
  err: string; // human-readable failure reason ("" on success)
}

// Summary is the two headline numbers the dashboard exists to show, computed from
// the whole event stream. successRate is 0..1; the latencies are milliseconds.
export interface Summary {
  successRate: number;
  medianMs: number;
  p95Ms: number;
  total: number; // how many utterances the summary is over
}
