import { beforeAll, expect, test } from "bun:test";
import { execFileSync } from "node:child_process";
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { join, resolve } from "node:path";

const root = resolve(import.meta.dir, "..");
const out = join(root, "dist", "npm");

function walk(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const p = join(dir, e.name);
    return e.isDirectory() ? walk(p) : [p];
  });
}

beforeAll(() => {
  execFileSync("bun", [join(root, "scripts", "build-npm.ts")], { cwd: root, stdio: "pipe" });
}, 60000);

test("publishes two public packages with valid export targets", () => {
  expect(readdirSync(out).sort()).toEqual(["compose", "ui"]);
  for (const name of ["ui", "compose"]) {
    const dir = join(out, name);
    const pkg = JSON.parse(readFileSync(join(dir, "package.json"), "utf8"));
    expect(pkg.name).toBe("@fastygo/" + name);
    expect(pkg.version).toBe("0.1.0");
    expect(pkg.license).toBe("Apache-2.0");
    expect(pkg.publishConfig.access).toBe("public");
    expect(existsSync(join(dir, "README.md"))).toBe(true);
    for (const [key, value] of Object.entries(pkg.exports)) {
      if (key.includes("*")) continue;
      const targets = typeof value === "string" ? [value] : Object.values(value as Record<string, string>);
      for (const target of targets) expect(existsSync(join(dir, target))).toBe(true);
    }
  }
});

test("panel sources have no references to internal workspace package names", () => {
  for (const file of walk(join(out, "ui")).filter((f) => /\.(ts|js|svelte|css)$/.test(f) || /\.(json)$/.test(f) && f.endsWith("tsconfig.json"))) {
    const text = readFileSync(file, "utf8");
    const refs = text.match(/(?:from\s*|import\s*\(?\s*|@import\s*)["']@fastygo\/core-[^"']+/g);
    expect(refs).toBeNull();
  }
  const icon = readFileSync(join(out, "ui", "web", "src", "lib", "Icon.svelte"), "utf8");
  expect(icon).not.toContain("node_modules/@fastygo/core-icons");
});

test("compiled generator and validator run under Node.js and Bun", () => {
  const compose = join(out, "compose");
  for (const runtime of ["node", "bun"]) {
    const code = "await import(" + JSON.stringify("file://" + join(compose, "packages", "specs", "validator", "specs-check.js")) + "); " +
      "const m = await import(" + JSON.stringify("file://" + join(compose, "tools", "compose", "svelte-emitter.js")) + "); " +
      "console.log(typeof m.compileManifestScreens);";
    const result = execFileSync(runtime, runtime === "node" ? ["--input-type=module", "-e", code] : ["-e", code], { encoding: "utf8" });
    expect(result.trim()).toBe("function");
  }
});
