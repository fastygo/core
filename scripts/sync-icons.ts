#!/usr/bin/env bun
// Syncs packages/specs/icons.json from packages/icons/mapping.json.
// Usage: bun scripts/sync-icons.ts [--check]
import { existsSync, readFileSync, writeFileSync } from "node:fs";
import { join, resolve } from "node:path";

const root = resolve(import.meta.dir, "..");
const checkOnly = process.argv.includes("--check");
const mappingPath = join(root, "packages", "icons", "mapping.json");
const outPath = join(root, "packages", "specs", "icons.json");

type MapEntry = { path: string; aliases?: string[] };
const mapping = JSON.parse(readFileSync(mappingPath, "utf8")) as Record<string, MapEntry>;
const keyRe = /^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$/;
const pathRe = /^(solid|regular)\/[a-z0-9]+(?:-[a-z0-9]+)*\.svg$/;

const icons: Record<string, { source: string }> = {};
for (const key of Object.keys(mapping).sort()) {
  const entry = mapping[key];
  if (!keyRe.test(key) || !pathRe.test(entry.path)) continue;
  icons[key] = { source: entry.path };
  for (const alias of entry.aliases ?? []) {
    if (keyRe.test(alias) && !icons[alias] && !mapping[alias]) {
      icons[alias] = { source: entry.path };
    }
  }
}
const sorted: Record<string, { source: string }> = {};
for (const k of Object.keys(icons).sort()) sorted[k] = icons[k];

const manifest = JSON.stringify(
  {
    specVersion: 2,
    kind: "icons",
    fallback: "database",
    icons: sorted,
  },
  null,
  2,
) + "\n";

if (checkOnly) {
  if (!existsSync(outPath) || readFileSync(outPath, "utf8") !== manifest) {
    console.error("packages/specs/icons.json is out of date; run: bun run icons:sync");
    process.exit(1);
  }
  console.log(`OK: packages/specs/icons.json matches packages/icons/mapping.json (${Object.keys(sorted).length} icons).`);
} else {
  writeFileSync(outPath, manifest, "utf8");
  console.log(`Wrote packages/specs/icons.json (${Object.keys(sorted).length} icons).`);
}
