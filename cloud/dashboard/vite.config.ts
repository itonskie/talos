import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// During `npm run dev`, the Vite dev server serves the page on :5173 and proxies
// the WebSocket at /ws through to the Go server on :8081 — so the front-end has one
// origin and you don't fight CORS. In production the Go server serves the built
// dist/ itself, so no proxy is involved.
export default defineConfig({
  plugins: [react()],
  server: {
    proxy: {
      "/ws": { target: "ws://localhost:8081", ws: true },
    },
  },
  test: {
    globals: true,
    environment: "node",
  },
});
