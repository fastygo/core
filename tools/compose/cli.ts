#!/usr/bin/env bun
// Spec-to-runtime screen and design CSS compiler.
//
//   bun tools/compose/cli.ts design [--check]
//   bun tools/compose/cli.ts screens --manifest <path> --out <dir> [--check]
import { existsSync, readFileSync, writeFileSync } from "node:fs";
import { join, resolve } from "node:path";
import { generateDesignCss } from "./design-css";
import { compileCoreScreens, compileManifestScreens } from "./svelte-emitter";

const root = resolve(import.meta.dir, "../..");
const args = process.argv.slice(2);
const cmd = args[0];
const checkOnly = args.includes("--check");

function arg(flag: string): string | undefined {
  const i = args.indexOf(flag);
  return i >= 0 ? args[i + 1] : undefined;
}

if (cmd === "design") {
  const specsRoot = join(root, "packages", "specs");
  const target = join(root, "web", "src", "styles", "composed.css");
  const css = generateDesignCss(specsRoot);
  if (checkOnly) {
    if (!existsSync(target) || readFileSync(target, "utf8") !== css) {
      console.error("web/src/styles/composed.css is out of date; run: bun run compose:design");
      process.exit(1);
    }
    console.log("OK: web/src/styles/composed.css matches packages/specs/design/*.json.");
  } else {
    writeFileSync(target, css);
    console.log(`OK: wrote ${target}`);
  }
} else if (cmd === "screens") {
  const manifest = arg("--manifest");
  const out = arg("--out");
  if (!manifest || !out) {
    console.error("usage: cli.ts screens --manifest <path> --out <dir> [--check]");
    process.exit(1);
  }
  const res = compileManifestScreens(manifest, resolve(out), checkOnly);
  if (checkOnly) {
    if (res.diffs.length) {
      console.error("Generated screens are out of date: " + res.diffs.join(", "));
      process.exit(1);
    }
    console.log(`OK: ${res.files.length} generated screen files match specs.`);
  } else {
    console.log(`OK: generated ${res.files.length} screen files into ${out}`);
  }
} else if (cmd === "core-screens") {
  const screensDir = join(root, "packages", "specs", "screens");
  const outDir = join(root, "web", "src", "generated");
  const res = compileCoreScreens(screensDir, outDir, checkOnly);
  if (checkOnly) {
    if (res.diffs.length) {
      console.error("Generated core screens are out of date: " + res.diffs.join(", "));
      process.exit(1);
    }
    console.log(`OK: ${res.files.length} generated core screen files match packages/specs/screens/*.json.`);
  } else {
    console.log(`OK: generated ${res.files.length} core screen files into ${outDir}`);
  }
} else {
  console.error("usage: cli.ts <design|screens|core-screens> [options]");
  process.exit(1);
}
