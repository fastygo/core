#!/usr/bin/env bun
// Verifies shared en/ru i18n dictionaries and rejects hardcoded user-facing literals in screen specs.
import { readdirSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";

const root = resolve(import.meta.dir, "..");
const i18nDir = join(root, "packages", "specs", "i18n");
const files = readdirSync(i18nDir).filter((f) => f.endsWith(".json")).sort();
const issues: string[] = [];

if (JSON.stringify(files) !== JSON.stringify(["en.json", "ru.json"])) {
  issues.push(`expected only en.json and ru.json in packages/specs/i18n, got: ${files.join(", ")}`);
}

const en = JSON.parse(readFileSync(join(i18nDir, "en.json"), "utf8")) as Record<string, string>;
const ru = JSON.parse(readFileSync(join(i18nDir, "ru.json"), "utf8")) as Record<string, string>;

const enKeys = Object.keys(en).sort();
const ruKeys = Object.keys(ru).sort();
for (const k of enKeys) {
  if (!(k in ru)) issues.push(`missing ru translation for key "${k}"`);
  if (!en[k] || !en[k].trim()) issues.push(`empty en translation for key "${k}"`);
}
for (const k of ruKeys) {
  if (!(k in en)) issues.push(`extra ru translation key "${k}" not in en.json`);
  if (!ru[k] || !ru[k].trim()) issues.push(`empty ru translation for key "${k}"`);
}

const screensDir = join(root, "packages", "specs", "screens");
const literalFields = new Set(["text", "label", "title", "placeholder", "confirm"]);
const allowedPunct = /^[\/·•—\-:,.*()\s]+$/;

function walkScreen(file: string, node: any, path: string) {
  if (!node || typeof node !== "object") return;
  if (Array.isArray(node)) {
    node.forEach((item, i) => walkScreen(file, item, `${path}[${i}]`));
    return;
  }
  for (const [k, v] of Object.entries(node)) {
    if (literalFields.has(k) && typeof v === "string" && v.trim() !== "" && !allowedPunct.test(v)) {
      issues.push(`${file} ${path}.${k}: hardcoded user-facing literal "${v}" (use { "t": "..." })`);
    } else if (k !== "description" && k !== "id" && k !== "route" && k !== "name") {
      walkScreen(file, v, `${path}.${k}`);
    }
  }
}

for (const f of readdirSync(screensDir).filter((x) => x.endsWith(".json")).sort()) {
  const spec = JSON.parse(readFileSync(join(screensDir, f), "utf8"));
  walkScreen(`packages/specs/screens/${f}`, spec.view, "view");
  if (typeof spec.title === "string") {
    issues.push(`packages/specs/screens/${f} title: hardcoded literal "${spec.title}" (use { "t": "..." })`);
  }
}

if (issues.length > 0) {
  console.error("i18n check failed:");
  for (const i of issues) console.error("  -", i);
  process.exit(1);
}
console.log(`OK: shared en/ru dictionaries match (${enKeys.length} keys) and screen specs have no hardcoded literals.`);
