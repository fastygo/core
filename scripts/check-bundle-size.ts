#!/usr/bin/env bun
// Enforces the docs/slo.md bundle budget: raw JS + CSS under 600 KB in web/dist/assets.
import { readdirSync, statSync } from "node:fs";
import { join } from "node:path";

const BUDGET_BYTES = 600 * 1024;
const assetsDir = join(process.cwd(), "web/dist/assets");
const entries = readdirSync(assetsDir);

let jsBytes = 0;
let cssBytes = 0;
for (const name of entries) {
  const full = join(assetsDir, name);
  const size = statSync(full).size;
  if (name.endsWith(".js")) jsBytes += size;
  else if (name.endsWith(".css")) cssBytes += size;
}
const total = jsBytes + cssBytes;
const kb = (b: number) => (b / 1024).toFixed(2) + " KB";
console.log(`bundle:check — JS ${kb(jsBytes)} + CSS ${kb(cssBytes)} = ${kb(total)} (budget ${kb(BUDGET_BYTES)})`);
if (total > BUDGET_BYTES) {
  console.error(`FAIL: raw JS + CSS bundle ${kb(total)} exceeds ${kb(BUDGET_BYTES)} SLO budget`);
  process.exit(1);
}
