#!/usr/bin/env bun
// Spec-to-runtime screen, design CSS, and full panel bundle compiler.
//
//   bun tools/compose/cli.ts design [--check]
//   bun tools/compose/cli.ts screens --manifest <path> --out <dir> [--contract <path>] [--check]
//   bun tools/compose/cli.ts core-screens [--check]
//   bun tools/compose/cli.ts build --out <distDir> [--manifest <path>] [--generated <dir>] [--contract <path>] [--mode build|check|test]
import { cpSync, existsSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { basename, dirname, join, resolve } from "node:path";
import { generateDesignCss } from "./design-css";
import { readdirSync } from "node:fs";
import { compileCoreScreens, compileManifestScreens, compileManifestsScreens, validateContract, validateSpecAgainstContract } from "./svelte-emitter";

const root = resolve(import.meta.dir, "../..");
const args = process.argv.slice(2);
const cmd = args[0];
const checkOnly = args.includes("--check");

function arg(flag: string): string | undefined {
  const i = args.indexOf(flag);
  return i >= 0 ? args[i + 1] : undefined;
}

function argAll(flag: string): string[] {
  const out: string[] = [];
  for (let i = 0; i < args.length; i++) {
    if (args[i] === flag && args[i + 1] && !args[i + 1].startsWith("--")) {
      out.push(args[i + 1]);
      i++;
    }
  }
  return out;
}

function resolveManifests(): string[] {
  const out = [...argAll("--manifest")];
  const file = arg("--manifests-file");
  if (file) {
    const parsed = JSON.parse(readFileSync(resolve(file), "utf8"));
    if (!Array.isArray(parsed)) throw new Error("--manifests-file must contain a JSON array of paths");
    for (const p of parsed) if (typeof p === "string" && p.trim()) out.push(p.trim());
  }
  return out;
}

if (args.includes("--contract")) {
  const i = args.indexOf("--contract");
  if (!args[i + 1] || args[i + 1].startsWith("--")) {
    console.error("--contract requires a path");
    process.exit(1);
  }
}

function runCmd(cmdArgs: string[], cwd: string, env: NodeJS.ProcessEnv = process.env): void {
  const p = Bun.spawnSync(cmdArgs, { cwd, env, stdout: "inherit", stderr: "inherit" });
  if (p.exitCode !== 0) process.exit(p.exitCode ?? 1);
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
  const manifests = resolveManifests();
  const out = arg("--out");
  const contract = arg("--contract");
  if (!manifests.length || !out) {
    console.error("usage: cli.ts screens --manifest <path> [--manifest <path>...] --out <dir> [--contract <path>] [--check]");
    process.exit(1);
  }
  const res = compileManifestsScreens(manifests, resolve(out), checkOnly, contract);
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
} else if (cmd === "build") {
  const mode = arg("--mode") ?? "build";
  const manifests = resolveManifests();
  const contract = arg("--contract");
  const outDist = arg("--out");
  if (mode === "build" && !outDist) {
    console.error("usage: cli.ts build --out <distDir> [--manifest <path>] [--generated <dir>] [--contract <path>] [--mode build|check|test]");
    process.exit(1);
  }

  // 1. Always generate core screens at build time (gitignored in core).
  const coreScreensDir = join(root, "packages", "specs", "screens");
  if (contract) {
    const c = validateContract(JSON.parse(readFileSync(resolve(contract), "utf8")));
    const errors: string[] = [];
    for (const f of readdirSync(coreScreensDir).filter((f) => f.endsWith(".json"))) {
      const spec = JSON.parse(readFileSync(join(coreScreensDir, f), "utf8"));
      errors.push(...validateSpecAgainstContract(spec, c, "core/" + f));
    }
    if (errors.length) {
      console.error(errors.join("\n"));
      process.exit(1);
    }
  }
  const coreOutDir = join(root, "web", "src", "generated");
  compileCoreScreens(coreScreensDir, coreOutDir, false);

  // 2. Optionally generate app module screens from manifest + contract.
  let env: NodeJS.ProcessEnv = { ...process.env };
  if (manifests.length > 0) {
    const absManifests = manifests.map((m) => resolve(m));
    const dirName = absManifests.length === 1 ? basename(dirname(absManifests[0])) : "modules";
    const genDir = resolve(arg("--generated") ?? join(process.cwd(), "web", "generated", dirName));
    const res = compileManifestsScreens(absManifests, genDir, false, contract);
    console.log(`OK: generated ${res.files.length} module screen files into ${genDir}`);
    env.ADMINITY_SCREENS_ENTRY = join(genDir, "registry.ts");
  }

  // 3. Run Vite build / svelte-check / vitest in core's web workspace.
  const webDir = join(root, "web");
  if (mode === "check") {
    runCmd(["bunx", "svelte-check", "--tsconfig", "./tsconfig.json"], webDir, env);
  } else if (mode === "test") {
    runCmd(["bunx", "vitest", "run"], webDir, env);
  } else if (mode === "build") {
    runCmd(["bunx", "vite", "build"], webDir, env);
    const builtDist = join(webDir, "dist");
    if (!existsSync(join(builtDist, "index.html"))) {
      console.error("core panel build did not produce web/dist/index.html");
      process.exit(1);
    }
    const targetDist = resolve(outDist!);
    rmSync(targetDist, { recursive: true, force: true });
    cpSync(builtDist, targetDist, { recursive: true });
    console.log(`OK: copied panel bundle to ${targetDist}`);
  } else {
    console.error(`unknown --mode "${mode}" (expected build|check|test)`);
    process.exit(1);
  }
} else {
  console.error("usage: cli.ts <design|screens|core-screens|build> [options]");
  process.exit(1);
}
