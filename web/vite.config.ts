import { resolve } from "node:path";
import { defineConfig } from "vitest/config";
import { svelte } from "@sveltejs/vite-plugin-svelte";

const screensEntry = process.env.ADMINITY_SCREENS_ENTRY
  ? resolve(process.env.ADMINITY_SCREENS_ENTRY)
  : undefined;

// The build goes into web/dist; a starter embeds it or copies it into its binary.
export default defineConfig({
  plugins: [svelte()],
  base: "./",
  define: { __ADMINITY_GENERATED_SCREENS__: JSON.stringify(process.env.ADMINITY_GENERATED_SCREENS === "1") },
  build: { outDir: "dist", emptyOutDir: true },
  server: { proxy: { "/admin/api": "http://127.0.0.1:8080" } },
  resolve: {
    conditions: ["browser"],
    alias: [
      { find: /^editory$/, replacement: resolve(__dirname, "vendor/editory/index.js") },
      { find: /^@ui8kit\/editory-svelte$/, replacement: resolve(__dirname, "vendor/editory-svelte/index.js") },
      { find: /^@ui8kit\/editory-svelte\/style\.css$/, replacement: resolve(__dirname, "vendor/editory-svelte/style.css") },
      ...(screensEntry
      ? [
          { find: /^\.\/lib\/module-screens$/, replacement: screensEntry },
          { find: "@adminity/module-screens", replacement: screensEntry },
          { find: "@adminity/core-web", replacement: resolve(__dirname, "src") },
        ]
      : [{ find: "@adminity/core-web", replacement: resolve(__dirname, "src") }]),
    ],
  },
  test: { environment: "jsdom", env: { TZ: "Europe/Moscow" } },
});
