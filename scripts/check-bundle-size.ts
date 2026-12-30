#!/usr/bin/env bun
// Enforces the docs/slo.md bundle budget: raw JS + CSS under 600 KB in web/dist/assets.
//
// The budget applies to the initial load: the entry chunks and everything they import statically,
// with their CSS. Chunks that are only loaded on demand (the lazily imported EditorY editor) are
// reported separately and are not part of the initial-load budget.
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";

const BUDGET_BYTES = 600 * 1024;
const assetsDir = join(process.cwd(), "web/dist/assets");
const entries = readdirSync(assetsDir);
const kb = (b: number) => (b / 1024).toFixed(2) + " KB";
const size = (name: string) => statSync(join(assetsDir, name)).size;
const jsFiles = entries.filter((n) => n.endsWith(".js"));
const read = (name: string) => readFileSync(join(assetsDir, name), "utf8");

const dynamicImports = (name: string) => [...read(name).matchAll(/import\(\s*["']\.\/([^"']+\.js)["']\s*\)/g)].map((m) => m[1]);
const staticImports = (name: string) => {
  const src = read(name);
  const out = new Set<string>();
  for (const m of src.matchAll(/(?:^|[;\n}])\s*(?:import|export)\s*(?:[^"'()]*?from\s*)?["']\.\/([^"']+\.js)["']/g)) out.add(m[1]);
  // Side-effect and re-export forms that the pattern above may miss.
  for (const m of src.matchAll(/\bfrom\s*["']\.\/([^"']+\.js)["']/g)) out.add(m[1]);
  for (const m of src.matchAll(/\bimport\s*["']\.\/([^"']+\.js)["']/g)) out.add(m[1]);
  for (const d of dynamicImports(name)) out.delete(d);
  return out;
};
const cssOf = (name: string) => [...read(name).matchAll(/["'](?:\.\/)?([^"'/]+\.css)["']/g)].map((m) => m[1]).filter((c) => entries.includes(c));

// Entry chunks are the scripts referenced by index.html.
const htmlSrc = readFileSync(join(assetsDir, "..", "index.html"), "utf8");
const queue = [...htmlSrc.matchAll(/assets\/([^"']+\.js)/g)].map((m) => m[1]).filter((n) => jsFiles.includes(n));
if (!queue.length) {
  console.error("bundle:check — no entry script found in web/dist/index.html");
  process.exit(1);
}
const initialJs = new Set<string>();
while (queue.length) {
  const n = queue.pop()!;
  if (initialJs.has(n)) continue;
  initialJs.add(n);
  for (const dep of staticImports(n)) if (jsFiles.includes(dep)) queue.push(dep);
}
const initialCss = new Set<string>();
for (const n of initialJs) for (const c of cssOf(n)) initialCss.add(c);
const html = readFileSync(join(assetsDir, "..", "index.html"), "utf8");
for (const m of html.matchAll(/assets\/([^"']+\.css)/g)) initialCss.add(m[1]);

let jsBytes = 0;
let cssBytes = 0;
let lazyBytes = 0;
const lazy: string[] = [];
for (const name of entries) {
  if (name.endsWith(".js")) {
    if (initialJs.has(name)) jsBytes += size(name);
    else { lazyBytes += size(name); lazy.push(name); }
  } else if (name.endsWith(".css")) {
    if (initialCss.has(name)) cssBytes += size(name);
    else { lazyBytes += size(name); lazy.push(name); }
  }
}
if (lazyBytes) console.log(`bundle:check — on-demand chunks (not initial load): ${kb(lazyBytes)} [${lazy.join(", ")}]`);
const total = jsBytes + cssBytes;
console.log(`bundle:check — initial JS ${kb(jsBytes)} + CSS ${kb(cssBytes)} = ${kb(total)} (budget ${kb(BUDGET_BYTES)})`);
if (total > BUDGET_BYTES) {
  console.error(`FAIL: raw JS + CSS bundle ${kb(total)} exceeds ${kb(BUDGET_BYTES)} SLO budget`);
  process.exit(1);
}
