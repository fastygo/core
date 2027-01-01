import { beforeAll, expect, test } from "bun:test";
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, mkdtempSync, readdirSync, readFileSync, rmSync, statSync } from "node:fs";
import { createRequire } from "node:module";
import { tmpdir } from "node:os";
import { dirname, isAbsolute, join, relative, resolve } from "node:path";
import { compileCoreScreens } from "../tools/compose/svelte-emitter";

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


test("every relative import in the packed npm packages resolves inside the package", () => {
  const ts = createRequire(join(root, "web", "package.json"))("typescript");
  function specs(file:string,text:string):string[] {
   const found:string[]=[];
   const scan=(source:string,kind:any)=>{
     const sf=ts.createSourceFile(file,source,ts.ScriptTarget.Latest,true,kind);
     const visit=(n:any)=>{
       if ((ts.isImportDeclaration(n)||ts.isExportDeclaration(n)) && n.moduleSpecifier && ts.isStringLiteral(n.moduleSpecifier)) found.push(n.moduleSpecifier.text);
       else if (ts.isImportEqualsDeclaration(n) && ts.isExternalModuleReference(n.moduleReference) && ts.isStringLiteral(n.moduleReference.expression)) found.push(n.moduleReference.expression.text);
       else if (ts.isImportTypeNode(n) && ts.isLiteralTypeNode(n.argument) && ts.isStringLiteral(n.argument.literal)) found.push(n.argument.literal.text);
       else if (ts.isCallExpression(n)) {
         const expr=n.expression;
         if (expr.kind===ts.SyntaxKind.ImportKeyword || (ts.isIdentifier(expr)&&expr.text==="require")) {
           if(n.arguments[0] && ts.isStringLiteralLike(n.arguments[0])) found.push(n.arguments[0].text);
         } else if (ts.isPropertyAccessExpression(expr) && expr.getText(sf)==="import.meta.glob") {
           const arg=n.arguments[0];
           const args=arg && ts.isArrayLiteralExpression(arg)?arg.elements:[arg];
           for(const a of args) if(a && ts.isStringLiteralLike(a)) found.push(a.text.replace(/^!/,""));
         }
       }
       ts.forEachChild(n,visit);
     };
     visit(sf);
   };
   if(file.endsWith(".css")) {
     const css=text.replace(/\/\*[\s\S]*?\*\//g,"");
     for(const m of css.matchAll(/@import\s+(?:url\(\s*)?["']([^"']+)["']/g)) found.push(m[1]);
     for(const m of css.matchAll(/url\(\s*["']?(\.\.?(?:\/[^"')\s]*)?)["']?\s*\)/g)) found.push(m[1]);
   } else if(file.endsWith(".svelte")) {
     for(const m of text.matchAll(/<script\b[^>]*>([\s\S]*?)<\/script>/g)) scan(m[1],ts.ScriptKind.TS);
     for(const m of text.matchAll(/<style\b[^>]*>([\s\S]*?)<\/style>/g)) {
       for(const a of m[1].matchAll(/@import\s+(?:url\(\s*)?["']([^"']+)["']/g)) found.push(a[1]);
     }
   } else scan(text,ts.ScriptKind.TS);
   return found;
  }

  function isFile(p:string){try{return statSync(p).isFile()}catch{return false}}

  const temp = mkdtempSync(join(tmpdir(), "fastygo-npm-pack-"));
  const missing: string[] = [];
  let checked = 0;
  try {
    for (const name of ["ui", "compose"]) {
      const dir = join(temp, name);
      mkdirSync(dir);
      const packed = JSON.parse(execFileSync(
        "npm",
        ["pack", join(out, name), "--ignore-scripts", "--offline", "--json", "--pack-destination", dir],
        { cwd: dir, encoding: "utf8", stdio: ["ignore", "pipe", "pipe"] },
      ));
      const filename = Array.isArray(packed) ? packed[0].filename : (Object.values(packed)[0] as { filename: string }).filename;
      execFileSync("tar", ["-xzf", join(dir, filename), "-C", dir]);
      const pkg = join(dir, "package");

      if (name === "ui") {
        for (const file of [
          "client.ts",
          "headless.ts",
          "svelte/index.ts",
          "svelte/Login.svelte",
          "svelte/SocialAccounts.svelte",
          "svelte/PasswordConfirmation.svelte",
          "svelte/auth-widgets.css",
        ]) {
          expect(existsSync(join(pkg, "packages/auth-widgets/src", file))).toBe(true);
        }
        const login = readFileSync(join(pkg, "packages/auth-widgets/src/svelte/Login.svelte"), "utf8");
        expect(login).toContain('from "../../../ui/ui/index.svelte"');
        expect(login).not.toContain("@fastygo/core-ui");

        // Consumers generate the panel screens with @fastygo/compose after installing the UI package.
        compileCoreScreens(join(root, "packages", "specs", "screens"), join(pkg, "web", "src", "generated"));
      }

      const all = walk(pkg);
      for (const file of all.filter((f) => /\.(ts|js|mjs|svelte|css)$/.test(f))) {
        const relFile = relative(pkg, file).split("\\").join("/");
        for (const spec of new Set(specs(file, readFileSync(file, "utf8")))) {
          if (!(spec === "." || spec === ".." || spec.startsWith("./") || spec.startsWith("../"))) continue;
          checked++;
          const clean = spec.split(/[?#]/)[0];
          const target = resolve(dirname(file), clean);
          const rel = relative(pkg, target);
          let ok = !(rel === ".." || rel.startsWith("../") || isAbsolute(rel));
          if (ok) {
            if (clean.includes("*")) {
              const pattern = target
                .replace(/[+^$(){}|[\]\\.]/g, "\\$&")
                .replace(/\*\*/g, "\u0000")
                .replace(/\*/g, "[^/]*")
                .replace(/\u0000/g, ".*");
              ok = all.some((f) => new RegExp("^" + pattern + "$").test(f));
            } else {
              ok = [
                target,
                target + ".ts",
                target + ".js",
                target + ".d.ts",
                target + ".svelte",
                target + "/index.ts",
                target + "/index.js",
                target + ".svelte.ts",
                target.replace(/\.js$/, ".ts"),
              ].some(isFile);
            }
          }
          if (!ok) missing.push(name + ": " + relFile + " -> " + spec);
        }
      }
    }
  } finally {
    rmSync(temp, { recursive: true, force: true });
  }
  expect(checked).toBeGreaterThan(0);
  expect(missing).toEqual([]);
}, 60000);
