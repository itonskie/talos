import { useEffect, useRef, useState } from "react";
import type { VoiceEvent } from "./types";

// useEvents opens the WebSocket to the Go server, keeps it open, and accumulates
// every VoiceEvent it pushes. Returns the events (newest first) and whether the
// socket is currently connected. Auto-reconnects a few seconds after a drop so the
// dashboard heals itself if Talos restarts.
//
// React note (vs Python): a "hook" is a function whose name starts with `use` that
// lets a component subscribe to changing state. useState gives you a value + setter
// that re-renders on change; useEffect runs side effects (like opening a socket)
// after render and cleans them up. The empty dependency array [] means "run once on
// mount," like code in `__init__`.
export function useEvents(): { events: VoiceEvent[]; connected: boolean } {
  const [events, setEvents] = useState<VoiceEvent[]>([]);
  const [connected, setConnected] = useState(false);
  const wsRef = useRef<WebSocket | null>(null);

  useEffect(() => {
    let closed = false;
    let retry: ReturnType<typeof setTimeout>;

    const connect = () => {
      // Same-origin /ws: in dev, Vite proxies it to :8081; in prod the Go server
      // serves both the page and /ws, so this URL is correct either way.
      const proto = location.protocol === "https:" ? "wss" : "ws";
      const ws = new WebSocket(`${proto}://${location.host}/ws`);
      wsRef.current = ws;

      ws.onopen = () => setConnected(true);
      ws.onclose = () => {
        setConnected(false);
        if (!closed) retry = setTimeout(connect, 3000); // heal after a drop
      };
      ws.onmessage = (msg) => {
        const ev: VoiceEvent = JSON.parse(msg.data);
        // Newest first, capped so the log doesn't grow without bound. De-dupe by
        // seq in case history replay overlaps a live event on reconnect.
        setEvents((prev) => {
          if (prev.some((e) => e.seq === ev.seq)) return prev;
          return [ev, ...prev].slice(0, 200);
        });
      };
    };

    connect();
    return () => {
      closed = true;
      clearTimeout(retry);
      wsRef.current?.close();
    };
  }, []);

  return { events, connected };
}
