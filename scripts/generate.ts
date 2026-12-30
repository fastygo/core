#!/usr/bin/env bun
// Generates UI8Kit primitives from the vendored @ui8kit/codegen engine.
//
//   bun scripts/generate.ts            regenerate packages/ui (Svelte 5) in place
//   bun scripts/generate.ts --check    fail when packages/ui differs from the generator output
//   bun scripts/generate.ts --verify-runtimes
//                                      generate every other runtime, one at a time, into temp/<runtime>/
//                                      and check that the main-page primitives are present (temp/ is gitignored)
import { cp, mkdir, readdir, readFile, rm, stat } from "node:fs/promises";
import { join, relative } from "node:path";

const root = join(import.meta.dir, "..");
const codegen = join(root, "tools", "codegen");
const uiOut = join(root, "packages", "ui");
const temp = join(root, "temp");

async function run(args: string[], cwd = codegen) {
  const p = Bun.spawn(["bun", ...args], { cwd, stdout: "pipe", stderr: "pipe" });
  const [out, err, code] = await Promise.all([new Response(p.stdout).text(), new Response(p.stderr).text(), p.exited]);
  if (code !== 0) throw new Error(`bun ${args.join(" ")} failed:\n${out}${err}`);
  return out;
}

async function files(dir: string): Promise<string[]> {
  const out: string[] = [];
  async function walk(d: string) {
    for (const e of await readdir(d, { withFileTypes: true })) {
      const p = join(d, e.name);
      if (e.isDirectory()) await walk(p);
      else out.push(relative(dir, p));
    }
  }
  try { await walk(dir); } catch { /* missing dir */ }
  return out.sort();
}

// Files that belong to the npm package, not to the generator output.
const packageFiles = new Set(["package.json"]);
const isPackageFile = (f: string) => packageFiles.has(f) || f === "node_modules" || f.startsWith("node_modules/");

async function generateSvelte(out: string) {
  if (out === uiOut) {
    // Keep the package manifest and installed dependencies of the workspace package.
    for (const e of await readdir(out).catch(() => [] as string[])) {
      if (!isPackageFile(e)) await rm(join(out, e), { recursive: true, force: true });
    }
  } else {
    await rm(out, { recursive: true, force: true });
  }
  await run(["src/infrastructure/cli.ts", "generate", "--out", out, "--runtimes", "svelte"]);
  // Rules and specs are tooling metadata, not runtime code; keep only ui/ and utils/.
  await rm(join(out, "rules"), { recursive: true, force: true });
  await rm(join(out, "specs.json"), { force: true });
}

async function diffDirs(a: string, b: string): Promise<string[]> {
  const fa = (await files(a)).filter((f) => !isPackageFile(f)), fb = (await files(b)).filter((f) => !isPackageFile(f));
  const diffs: string[] = [];
  for (const f of new Set([...fa, ...fb])) {
    if (!fa.includes(f)) diffs.push(`only in committed: ${f}`);
    else if (!fb.includes(f)) diffs.push(`only in generated: ${f}`);
    else if ((await readFile(join(a, f), "utf8")) !== (await readFile(join(b, f), "utf8"))) diffs.push(`changed: ${f}`);
  }
  return diffs;
}

const args = new Set(process.argv.slice(2));
await run(["src/infrastructure/cli.ts", "check"]);

if (args.has("--verify-runtimes")) {
  const runtimes = ["react", "vue", "solid", "webcomponent", "templ", "htmltemplate", "jinja2", "twig", "latte", "minijinja"];
  await rm(temp, { recursive: true, force: true });
  for (const rt of runtimes) {
    const out = join(temp, rt);
    await run(["src/infrastructure/cli.ts", "generate", "--out", out, "--runtimes", rt]);
    const list = await files(out);
    const hasButton = list.some((f) => /(^|\/)button/i.test(f));
    if (!hasButton || list.length < 5) throw new Error(`${rt}: generated output looks incomplete (${list.length} files)`);
    console.log(`ok  ${rt.padEnd(13)} ${list.length} files -> temp/${rt}/`);
    await rm(out, { recursive: true, force: true }); // one runtime at a time
  }
  await rm(temp, { recursive: true, force: true });
  console.log("OK: every other runtime generates.");
} else if (args.has("--check")) {
  const scratch = join(temp, "svelte-check");
  await generateSvelte(scratch);
  const diffs = await diffDirs(uiOut, scratch);
  await rm(scratch, { recursive: true, force: true });
  if (diffs.length) {
    console.error("packages/ui is out of date; run: bun scripts/generate.ts\n" + diffs.join("\n"));
    process.exit(1);
  }
  console.log("OK: packages/ui matches the generator.");
} else {
  await generateSvelte(uiOut);
  console.log(`OK: generated ${(await files(uiOut)).length} Svelte files into packages/ui/`);
}
