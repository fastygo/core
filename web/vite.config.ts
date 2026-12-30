import { defineConfig } from "vitest/config";
import { svelte } from "@sveltejs/vite-plugin-svelte";

// The build goes into web/dist; a starter embeds it or copies it into its binary.
export default defineConfig({
  plugins: [svelte()],
  base: "./",
  build: { outDir: "dist", emptyOutDir: true },
  server: { proxy: { "/admin/api": "http://127.0.0.1:8080" } },
  resolve: { conditions: ["browser"] },
  test: { environment: "jsdom", env: { TZ: "Europe/Moscow" } },
});
