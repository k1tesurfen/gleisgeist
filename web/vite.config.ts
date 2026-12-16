import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// The build goes into the Go package that embeds it (internal/webui), so `gleisgeist run`
// serves the UI itself. In development, /api is proxied to a running backend:
//   GG_API=http://127.0.0.1:8099 npm run dev
export default defineConfig({
  plugins: [react()],
  build: {
    outDir: "../internal/webui/dist",
    emptyOutDir: true,
    sourcemap: false,
  },
  server: {
    port: 5173,
    proxy: { "/api": process.env.GG_API ?? "http://127.0.0.1:8099" },
  },
});
