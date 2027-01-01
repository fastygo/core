// Assembles the published npm packages from the core workspace. Output: dist/npm/{ui,compose}.
import { execFileSync } from "node:child_process";
import { chmodSync, copyFileSync, existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { dirname, join, posix, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const root = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const out = join(root, "dist", "npm");
const ts = createRequire(join(root, "web", "package.json"))("typescript");

const tracked = execFileSync("git", ["ls-files", "-z", "--", "packages", "web", "tools/compose"], { cwd: root, encoding: "utf8" })
  .split("\0").filter(Boolean);

const version = "0.1.0";
const web = JSON.parse(readFileSync(join(root, "web", "package.json"), "utf8"));

function replace(text: string, from: string, to: string): string {
  if (!text.includes(from)) throw new Error("Packaging rewrite did not match: " + from);
  return text.split(from).join(to);
}

function write(pkg: string, file: string, data: string | Buffer): void {
  const target = join(out, pkg, file);
  mkdirSync(dirname(target), { recursive: true });
  writeFileSync(target, data);
}

// Find actual module specifiers, leaving comments and ordinary strings unchanged.
function moduleSpecifiers(file: string, text: string): Array<{ spec: string; start: number; end: number }> {
  const found: Array<{ spec: string; start: number; end: number }> = [];
  const scan = (source: string, offset: number) => {
    const sf = ts.createSourceFile(file, source, ts.ScriptTarget.Latest, true, ts.ScriptKind.TS);
    const add = (node: any) => {
      if (node && (ts.isStringLiteral(node) || ts.isNoSubstitutionTemplateLiteral(node))) {
        found.push({ spec: node.text, start: offset + node.getStart(sf), end: offset + node.getEnd() });
      }
    };
    const visit = (node: any) => {
      if (ts.isImportDeclaration(node) || ts.isExportDeclaration(node)) add(node.moduleSpecifier);
      else if (ts.isImportEqualsDeclaration(node) && ts.isExternalModuleReference(node.moduleReference)) add(node.moduleReference.expression);
      else if (ts.isImportTypeNode(node) && ts.isLiteralTypeNode(node.argument)) add(node.argument.literal);
      else if (
        ts.isCallExpression(node) &&
        (node.expression.kind === ts.SyntaxKind.ImportKeyword ||
          (ts.isIdentifier(node.expression) && node.expression.text === "require"))
      ) add(node.arguments[0]);
      ts.forEachChild(node, visit);
    };
    visit(sf);
  };
  if (file.endsWith(".svelte")) {
    for (const match of text.matchAll(/<script\b[^>]*>([\s\S]*?)<\/script>/g)) {
      const offset = match.index! + match[0].indexOf(">") + 1;
      scan(match[1], offset);
    }
  } else if (/\.(ts|js|mjs)$/.test(file)) {
    scan(text, 0);
  }
  return found;
}

function internalUiTarget(spec: string): string | undefined {
  if (spec === "@fastygo/core-ui") return "packages/ui/ui/index.svelte.ts";
  if (spec === "@fastygo/core-ui/utils") return "packages/ui/utils/index.ts";
  if (spec.startsWith("@fastygo/core-ui/utils/")) return "packages/ui/utils/" + spec.slice("@fastygo/core-ui/utils/".length);
  if (spec === "@fastygo/auth-widgets/client") return "packages/auth-widgets/src/client.ts";
  if (spec === "@fastygo/auth-widgets/headless") return "packages/auth-widgets/src/headless.ts";
  if (spec === "@fastygo/auth-widgets/svelte") return "packages/auth-widgets/src/svelte/index.ts";
  return undefined;
}

function rewriteUi(file: string, text: string): string {
  if (!file.startsWith("web/") && !file.startsWith("packages/auth-widgets/src/")) return text;
  const rel = (target: string) => {
    const p = posix.relative(posix.dirname(file), target);
    return p.startsWith(".") ? p : "./" + p;
  };
  if (file === "web/src/lib/Icon.svelte") {
    text = replace(text, '"@fastygo/core-icons/mapping.json"', JSON.stringify(rel("packages/icons/mapping.json")));
    for (const kind of ["solid", "regular"]) {
      text = replace(text, '"../../node_modules/@fastygo/core-icons/' + kind + '/*.svg"', JSON.stringify(rel("packages/icons/" + kind + "/*.svg")));
    }
  } else if (file === "web/src/styles/tokens.css") {
    text = text.replace(/@fastygo\/core-fonts\/([^";\s]+\.css)/g, (_: string, p: string) => rel("packages/fonts/" + p));
    text = text.replace(/@fastygo\/core-tokens\/([^";\s]+\.css)/g, (_: string, p: string) => rel("packages/tokens/" + p));
  } else if (file === "web/tsconfig.json") {
    text = replace(text, "../node_modules/@fastygo/core-ui/ui/", "../packages/ui/ui/");
  } else if (file === "web/vite.config.ts") {
    text = replace(text, 'import { resolve } from "node:path";', 'import { dirname, resolve } from "node:path";');
    text = replace(text, 'server: { proxy:', 'server: { fs: { allow: [resolve(__dirname, ".."), process.cwd(), resolve(__dirname, "../../.."), ...(screensEntry ? [dirname(screensEntry), resolve(dirname(screensEntry), "../../..")] : [])] }, proxy:');
    text = replace(text, 'test: { environment:', 'test: { server: { deps: { inline: [/@fastygo/, /@testing-library/, /svelte/] } }, environment:');
  }
  const imports = moduleSpecifiers(file, text);
  for (const item of imports.sort((a, b) => b.start - a.start)) {
    const target = internalUiTarget(item.spec);
    if (!target) continue;
    if (!existsSync(join(root, target))) throw new Error("Packaging import target does not exist: " + item.spec);
    text = text.slice(0, item.start) + JSON.stringify(rel(target).replace(/\.ts$/, "")) + text.slice(item.end);
  }
  for (const item of moduleSpecifiers(file, text)) {
    if (/^@fastygo\/(?:core-ui|auth-widgets)(?:\/|$)/.test(item.spec)) {
      throw new Error("Unpackaged internal import in " + file + ": " + item.spec);
    }
  }
  return text;
}

const lookup = [
  'import { createRequire as __createRequire } from "node:module";',
  'import { fileURLToPath as __fileURLToPath } from "node:url";',
  'import { dirname as __dirnameOf } from "node:path";',
  'const __dir = __dirnameOf(__fileURLToPath(import.meta.url));',
  'function __uiRoot(): string {',
  '  const require = __createRequire(import.meta.url);',
  '  return __dirnameOf(require.resolve("@fastygo/ui/package.json"));',
  '}',
  '',
].join("\n");

function rewriteCompose(file: string, text: string): string {
  text = text.replace(/^#!.*\n/, "").replace(/import\.meta\.dir\b/g, "__dir");
  let header = lookup;

  if (file === "tools/compose/cli.ts") {
    text = replace(text, 'const root = resolve(__dir, "../..");', 'const root = resolve(__dir, "../..");\nconst uiRoot = __uiRoot();');
    text = replace(text, 'join(root, "web"', 'join(uiRoot, "web"');
    const start = text.indexOf("function runCmd(");
    const end = text.indexOf('if (cmd === "design")');
    if (start < 0 || end < start) throw new Error("Packaging rewrite did not find runCmd");
    text = text.slice(0, start) + "function runCmd(cmdArgs: string[], cwd: string, env: NodeJS.ProcessEnv = process.env): void {\n  const name = cmdArgs[1];\n  let entry = \"\";\n  for (const from of [cwd, root, uiRoot, process.cwd()]) {\n    let dir = from;\n    while (!entry) {\n      const manifest = join(dir, \"node_modules\", name, \"package.json\");\n      if (existsSync(manifest)) {\n        const pkg = JSON.parse(readFileSync(manifest, \"utf8\"));\n        const bin = typeof pkg.bin === \"string\" ? pkg.bin : pkg.bin?.[name];\n        if (bin) entry = join(dirname(manifest), bin);\n      }\n      const parent = dirname(dir);\n      if (parent === dir) break;\n      dir = parent;\n    }\n    if (entry) break;\n  }\n  if (!entry) {\n    console.error(name + \" is not installed\");\n    process.exit(1);\n  }\n  const p = __spawnSync(process.execPath, [entry, ...cmdArgs.slice(2)], { cwd, env, stdio: \"inherit\" });\n  if (p.error) throw p.error;\n  if (p.status !== 0) process.exit(p.status ?? 1);\n}\n" + "\n" + text.slice(end);
    header += 'import { spawnSync as __spawnSync } from "node:child_process";\n';
  }

  if (file === "packages/specs/validator/specs-check.ts") {
    // Design system files live in @fastygo/ui; an explicit repository root is used as given.
    header += [
      'function __design(base: string, ...parts: string[]): string {',
      '  const own = resolve(__dir, "..", "..", "..");',
      '  return join(resolve(base) === own ? __uiRoot() : base, ...parts);',
      '}',
      'import { realpathSync as __realpathSync } from "node:fs";',
      'function __sameFile(p: string): boolean {',
      '  try { return __realpathSync(p) === __fileURLToPath(import.meta.url); } catch { return false; }',
      '}',
      '',
    ].join("\n");
    text = replace(text, 'join(root, "packages/tokens/skins"', '__design(root, "packages/tokens/skins"');
    text = replace(text, 'join(coreRoot, "packages/icons"', '__design(coreRoot, "packages/icons"');
    text = replace(text, 'join(root, "packages/icons"', '__design(root, "packages/icons"');
    text = replace(text, 'join(root, "packages/ui/', '__design(root, "packages/ui/');
    text = replace(text, "if (import.meta.main) {", 'if (process.argv[1] && __sameFile(process.argv[1])) {');
  }

  if (file === "tools/compose/design-css.ts" || file === "tools/compose/svelte-emitter.ts") return text;
  return header + text;
}

function addExtensions(code: string, file: string): string {
  const sf = ts.createSourceFile(file, code, ts.ScriptTarget.Latest, true, ts.ScriptKind.JS);
  const edits: { start: number; end: number; text: string }[] = [];
  const visit = (node: any) => {
    let spec: any;
    if ((ts.isImportDeclaration(node) || ts.isExportDeclaration(node)) && node.moduleSpecifier) spec = node.moduleSpecifier;
    if (spec && ts.isStringLiteral(spec) && spec.text.startsWith(".") && !posix.extname(spec.text)) {
      edits.push({ start: spec.getStart(sf), end: spec.getEnd(), text: JSON.stringify(spec.text + ".js") });
    }
    ts.forEachChild(node, visit);
  };
  visit(sf);
  for (const e of edits.sort((a, b) => b.start - a.start)) code = code.slice(0, e.start) + e.text + code.slice(e.end);
  return code;
}

rmSync(out, { recursive: true, force: true });

const compiler = new Set([
  "tools/compose/cli.ts",
  "tools/compose/design-css.ts",
  "tools/compose/svelte-emitter.ts",
  "packages/specs/validator/specs-check.ts",
]);

for (const file of tracked) {
  if (/(^|\/)(package\.json|bun\.lock)$/.test(file)) continue;
  if (file.startsWith("packages/tokens/scripts/")) continue;

  const isUi =
    /^packages\/(ui|tokens|icons|fonts)\//.test(file) ||
    (/^packages\/auth-widgets\/src\/.*\.(ts|svelte|css)$/.test(file) && !/\.test\.ts$/.test(file)) ||
    file.startsWith("web/") ||
    /^packages\/specs\/i18n\/(en|ru)\.json$/.test(file);
  const isCompose =
    compiler.has(file) ||
    (file.startsWith("packages/specs/") && !file.startsWith("packages/specs/validator/"));

  if (isUi) {
    const data = readFileSync(join(root, file));
    if (/\.(ts|js|svelte|css|json)$/.test(file)) write("ui", file, rewriteUi(file, data.toString("utf8")));
    else write("ui", file, data);
  }
  if (isCompose) {
    if (compiler.has(file)) {
      const source = rewriteCompose(file, readFileSync(join(root, file), "utf8"));
      const jsFile = file.replace(/\.ts$/, ".js");
      const result = ts.transpileModule(source, {
        fileName: file,
        reportDiagnostics: true,
        compilerOptions: { module: ts.ModuleKind.ESNext, target: ts.ScriptTarget.ES2022, isolatedModules: true },
      });
      const errors = (result.diagnostics ?? []).filter((d: any) => d.category === ts.DiagnosticCategory.Error);
      if (errors.length) throw new Error(file + ": " + errors.map((d: any) => ts.flattenDiagnosticMessageText(d.messageText, "\n")).join("\n"));
      let code = addExtensions(result.outputText, jsFile);
      if (file === "tools/compose/cli.ts") code = "#!/usr/bin/env node\n" + code;
      write("compose", jsFile, code);
      write("compose", ".src/" + file, source);
    } else {
      write("compose", file, readFileSync(join(root, file)));
    }
  }
}

// Type declarations for the compiled generator and validator.
{
  const src = join(out, "compose", ".src");
  const files = [...compiler].map((f) => join(src, f));
  const program = ts.createProgram(files, {
    declaration: true,
    emitDeclarationOnly: true,
    rootDir: src,
    outDir: join(out, "compose"),
    target: ts.ScriptTarget.ES2022,
    module: ts.ModuleKind.ESNext,
    moduleResolution: ts.ModuleResolutionKind.Bundler,
    skipLibCheck: true,
    strict: true,
  });
  const emitted = program.emit();
  for (const file of compiler) {
    const dts = join(out, "compose", file.replace(/\.ts$/, ".d.ts"));
    if (!existsSync(dts)) {
      const msgs = [...ts.getPreEmitDiagnostics(program), ...emitted.diagnostics]
        .slice(0, 20).map((d: any) => ts.flattenDiagnosticMessageText(d.messageText, "\n"));
      throw new Error("Missing declaration " + dts + "\n" + msgs.join("\n"));
    }
  }
  rmSync(src, { recursive: true, force: true });
}

// The panel's packaged auth constructor test reads this backend schema as a fixture.
const authSchema = "panel/authschema/auth.config.schema.json";
write("ui", authSchema, readFileSync(join(root, authSchema)));

const index = [
  'export * from "./tools/compose/design-css.js";',
  'export * from "./tools/compose/svelte-emitter.js";',
  'export { readSkins, validateSpecs } from "./packages/specs/validator/specs-check.js";',
  '',
].join("\n");
write("compose", "index.js", index);
write("compose", "index.d.ts", index);

write("ui", "web/package.json", JSON.stringify({ name: "@fastygo/core-panel", private: true, type: "module" }, null, 2) + "\n");

const external = (deps: Record<string, string>) =>
  Object.fromEntries(Object.entries(deps).filter(([name]) => !name.startsWith("@fastygo/") && name !== "svelte"));

const common = (name: string) => ({
  name: "@fastygo/" + name,
  version,
  license: "Apache-2.0",
  type: "module",
  repository: { type: "git", url: "git+https://github.com/fastygo/core.git", directory: "npm/" + name },
  publishConfig: { access: "public" },
});

const tsExport = (file: string) => ({ svelte: file, default: file });

const ui = {
  ...common("ui"),
  description: "fastygo/core design system and admin panel for Svelte 5: primitives, skins, tokens, icons, translations and the panel application.",
  svelte: "./packages/ui/ui/index.svelte.ts",
  module: "./packages/ui/ui/index.svelte.ts",
  types: "./packages/ui/ui/index.svelte.ts",
  exports: {
    ".": tsExport("./packages/ui/ui/index.svelte.ts"),
    "./utils": tsExport("./packages/ui/utils/index.ts"),
    "./utils/*": "./packages/ui/utils/*",
    "./ui/*": "./packages/ui/ui/*",
    "./tokens.css": "./packages/tokens/tokens.css",
    "./skins/*": "./packages/tokens/skins/*",
    "./icons": tsExport("./web/src/lib/Icon.svelte"),
    "./icons/mapping.json": "./packages/icons/mapping.json",
    "./icons/solid/*": "./packages/icons/solid/*",
    "./icons/regular/*": "./packages/icons/regular/*",
    "./fonts/ibm-plex-sans.css": "./packages/fonts/ibm-plex-sans.css",
    "./fonts/files/*": "./packages/fonts/files/*",
    "./i18n": tsExport("./web/src/lib/i18n.ts"),
    "./i18n/*": "./packages/specs/i18n/*",
    "./prefs": tsExport("./web/src/lib/prefs.ts"),
    "./styles.css": "./styles.css",
    "./web/*": "./web/src/*",
    "./package.json": "./package.json",
  },
  files: ["packages", "web", "panel/authschema/auth.config.schema.json", "styles.css", "LICENSE"],
  dependencies: { ...external(web.dependencies), ...external(web.devDependencies) },
  peerDependencies: { svelte: "^5" },
};

const compose = {
  ...common("compose"),
  description: "fastygo/core schema-first generator: compiles screen specifications into Svelte 5 and builds the admin panel.",
  main: "./index.js",
  module: "./index.js",
  types: "./index.d.ts",
  bin: { "fastygo-compose": "./tools/compose/cli.js" },
  exports: {
    ".": { types: "./index.d.ts", import: "./index.js", default: "./index.js" },
    "./validator": {
      types: "./packages/specs/validator/specs-check.d.ts",
      import: "./packages/specs/validator/specs-check.js",
      default: "./packages/specs/validator/specs-check.js",
    },
    "./specs/*": "./packages/specs/*",
    "./package.json": "./package.json",
  },
  files: ["index.js", "index.d.ts", "tools", "packages", "LICENSE"],
  engines: { node: ">=20" },
  dependencies: { "@fastygo/ui": version },
  peerDependencies: { svelte: "^5" },
  peerDependenciesMeta: { svelte: { optional: true } },
};

write("ui", "styles.css", [
  '@import "./web/src/styles/tokens.css";',
  '@import "./web/src/styles/app.css";',
  '@import "./web/src/styles/composed.css";',
  '',
].join("\n"));

for (const [name, manifest] of Object.entries({ ui, compose })) {
  write(name, "package.json", JSON.stringify(manifest, null, 2) + "\n");
  copyFileSync(join(root, "LICENSE"), join(out, name, "LICENSE"));
  const readme = join(root, "npm", name, "README.md");
  if (existsSync(readme)) copyFileSync(readme, join(out, name, "README.md"));
}
// Verify the rewritten workspace imports in the generated package.
for (const file of tracked) {
  const packaged = join(out, "ui", file);
  if (!existsSync(packaged) || !/\.(ts|js|svelte)$/.test(file)) continue;
  const source = readFileSync(join(root, file), "utf8");
  if (!source.includes("@fastygo/core-ui") && !source.includes("@fastygo/auth-widgets")) continue;
  const expected = moduleSpecifiers(file, source).flatMap((item) => {
    const target = internalUiTarget(item.spec);
    return target ? [resolve(out, "ui", target)] : [];
  });
  if (!expected.length) continue;
  const actual = new Set(
    moduleSpecifiers(file, readFileSync(packaged, "utf8"))
      .filter((item) => item.spec.startsWith("."))
      .flatMap((item) => {
              const path = resolve(dirname(packaged), item.spec);
              return [path, path + ".ts"];
            }),
  );
  for (const target of expected) {
    if (!actual.has(target) || !existsSync(target)) {
      throw new Error("Packaging rewrite did not resolve the UI import in " + file + ": " + target);
    }
  }
}

chmodSync(join(out, "compose", "tools", "compose", "cli.js"), 0o755);
console.log("Built npm packages in " + out);
