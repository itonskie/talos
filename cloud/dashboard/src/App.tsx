import { useEvents } from "./useEvents";
import { summarize } from "./metrics";
import type { VoiceEvent } from "./types";
import "./App.css";

// Human-readable label + CSS class for each pipeline outcome.
const STAGE_LABEL: Record<VoiceEvent["stage"], string> = {
  reply: "answered",
  no_speech: "no speech",
  no_llm: "no LLM",
  stt_error: "STT error",
  llm_error: "LLM error",
  send_error: "send error",
};

function fmtMs(ms: number): string {
  if (ms >= 1000) return `${(ms / 1000).toFixed(2)}s`;
  return `${Math.round(ms)}ms`;
}

export default function App() {
  const { events, connected } = useEvents();
  const summary = summarize(events); // <- the two headline numbers, live
  const latest = events[0] ?? null;

  return (
    <div className="app">
      <header>
        <h1>Talos — Mission Control</h1>
        <span className={connected ? "dot ok" : "dot down"}>
          {connected ? "live" : "reconnecting…"}
        </span>
      </header>

      {/* The two headline numbers the phase is judged on. */}
      <section className="metrics">
        <Metric label="Success rate" value={`${Math.round(summary.successRate * 100)}%`} sub={`${summary.total} utterances`} />
        <Metric label="Latency (median)" value={fmtMs(summary.medianMs)} sub="end-of-speech → reply" />
        <Metric label="Latency (p95)" value={fmtMs(summary.p95Ms)} sub="worst 1-in-20" />
      </section>

      {/* Live transcript reveal: "listening…" until an utterance lands. */}
      <section className="transcript">
        {latest ? (
          <>
            <div className="heard">{latest.transcript || "—"}</div>
            {latest.answer && <div className="answer">↳ {latest.answer}</div>}
            <div className="meta">
              <span className={`badge ${latest.stage}`}>{STAGE_LABEL[latest.stage]}</span>
              <span>{fmtMs(latest.totalMillis)}</span>
              {latest.err && <span className="err">{latest.err}</span>}
            </div>
          </>
        ) : (
          <div className="heard listening">listening…</div>
        )}
      </section>

      {/* The event log: every utterance, newest first. */}
      <section className="log">
        <h2>Utterances</h2>
        <table>
          <thead>
            <tr><th>#</th><th>heard</th><th>answer</th><th>outcome</th><th>latency</th></tr>
          </thead>
          <tbody>
            {events.map((e) => (
              <tr key={e.seq}>
                <td>{e.seq}</td>
                <td>{e.transcript || <em>—</em>}</td>
                <td>{e.answer || <em>—</em>}</td>
                <td><span className={`badge ${e.stage}`}>{STAGE_LABEL[e.stage]}</span></td>
                <td>{fmtMs(e.totalMillis)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>
    </div>
  );
}

function Metric({ label, value, sub }: { label: string; value: string; sub: string }) {
  return (
    <div className="metric">
      <div className="metric-value">{value}</div>
      <div className="metric-label">{label}</div>
      <div className="metric-sub">{sub}</div>
    </div>
  );
}
