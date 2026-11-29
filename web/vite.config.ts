import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

// In dev, the Go server runs on :8080 and Vite proxies the API to it.
export default defineConfig({
  plugins: [react()],
  server: {
    proxy: {
      "/api": { target: "http://localhost:8080", changeOrigin: true },
      "/healthz": "http://localhost:8080",
    },
  },
  build: { outDir: "dist", emptyOutDir: true, sourcemap: false },
});
