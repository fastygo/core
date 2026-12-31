#!/usr/bin/env bun
// Validates runtime-independent Adminity specs. No external dependencies.
//   bun run specs:check [--root <repository>] [--module <repository>/design/modules/<name> ...]
import { existsSync, readdirSync, readFileSync, realpathSync, statSync } from "node:fs";
import { basename, dirname, isAbsolute as pathIsAbsolute, join, relative, resolve, sep as sepPath } from "node:path";

type J = any;
type Issue = { file: string; path: string; message: string };
type Use =
  | { kind: "grid"; mode: "layout" | "inner" | "control-gap" | "overlay-offset"; value: J; path: string }
  | { kind: "type"; type: string; name: string; path: string }
  | { kind: "icon"; name: string; path: string; allowFile?: boolean }
  | { kind: "touch"; value: J; path: string };

const isObj = (v: J): v is Record<string, J> => v !== null && typeof v === "object" && !Array.isArray(v);
const has = (o: J, k: string) => isObj(o) && Object.prototype.hasOwnProperty.call(o, k);
const ptr = (k: string | number) => "/" + String(k).replace(/~/g, "~0").replace(/\//g, "~1");

function equal(a: J, b: J): boolean {
  if (a === b) return true;
  if (Array.isArray(a) && Array.isArray(b)) return a.length === b.length && a.every((v, i) => equal(v, b[i]));
  if (isObj(a) && isObj(b)) {
    const ak = Object.keys(a), bk = Object.keys(b);
    return ak.length === bk.length && ak.every((k) => has(b, k) && equal(a[k], b[k]));
  }
  return false;
}

const known = new Set([
  "$schema", "$id", "$ref", "$defs", "$comment", "title", "description", "default", "examples",
  "type", "const", "enum", "properties", "required", "additionalProperties", "propertyNames",
  "minProperties", "maxProperties", "items", "prefixItems", "minItems", "maxItems", "uniqueItems",
  "oneOf", "anyOf", "allOf", "not", "minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum",
  "multipleOf", "minLength", "maxLength", "pattern", "if", "then", "else", "dependentRequired",
  "x-files", "x-grid", "x-tokenType", "x-icon", "x-touch",
]);

function typeOk(t: string, v: J): boolean {
  switch (t) {
    case "object": return isObj(v);
    case "array": return Array.isArray(v);
    case "integer": return typeof v === "number" && Number.isInteger(v);
    case "number": return typeof v === "number" && Number.isFinite(v);
    case "null": return v === null;
    default: return typeof v === t;
  }
}

type Local = { path: string; message: string };
type Result = { errors: Local[]; uses: Use[] };

class Schemas {
  cache = new Map<string, J>();
  constructor(private dir: string) {}

  load(file: string): J {
    const abs = resolve(this.dir, file);
    if (!this.cache.has(abs)) {
      const data = JSON.parse(readFileSync(abs, "utf8"));
      if (data.$schema !== "https://json-schema.org/draft/2020-12/schema")
        throw new Error(file + ": expected JSON Schema draft 2020-12");
      this.check(data, file);
      this.cache.set(abs, data);
    }
    return this.cache.get(abs);
  }

  // Fail closed if a schema uses a keyword this validator does not implement.
  check(s: J, file: string): void {
    if (typeof s === "boolean") return;
    if (!isObj(s)) throw new Error(file + ": invalid schema");
    for (const k of Object.keys(s)) if (!known.has(k)) throw new Error(file + ": unsupported schema keyword " + k);
    for (const k of ["properties", "$defs"]) if (s[k]) for (const v of Object.values(s[k])) this.check(v, file);
    for (const k of ["additionalProperties", "propertyNames", "items", "not", "if", "then", "else"])
      if (s[k] !== undefined) this.check(s[k], file);
    for (const k of ["oneOf", "anyOf", "allOf", "prefixItems"]) if (s[k]) for (const v of s[k]) this.check(v, file);
  }

  ref(file: string, ref: string): { s: J; file: string } {
    const i = ref.indexOf("#");
    const p = i < 0 ? ref : ref.slice(0, i);
    const frag = i < 0 ? "" : ref.slice(i + 1);
    const next = p ? resolve(dirname(file), p) : file;
    let s = this.load(next);
    if (frag) for (const part of frag.slice(1).split("/")) {
      const key = decodeURIComponent(part).replace(/~1/g, "/").replace(/~0/g, "~");
      if (!has(s, key)) throw new Error("Unresolved $ref " + ref + " in " + file);
      s = s[key];
    }
    return { s, file: next };
  }

  validate(s: J, v: J, file: string, path = ""): Result {
    const out: Result = { errors: [], uses: [] };
    const err = (message: string, p = path) => out.errors.push({ path: p, message });
    const sub = (schema: J, value: J, p: string): void => {
      const r = this.validate(schema, value, file, p);
      out.errors.push(...r.errors);
      out.uses.push(...r.uses);
    };
    if (s === true) return out;
    if (s === false) { err("value is not allowed"); return out; }

    if (s.$ref) {
      const r = this.ref(file, s.$ref);
      const rr = this.validate(r.s, v, r.file, path);
      out.errors.push(...rr.errors);
      out.uses.push(...rr.uses);
    }
    if (s.type) {
      const types = Array.isArray(s.type) ? s.type : [s.type];
      if (!types.some((t: string) => typeOk(t, v))) err("expected " + types.join(" or "));
    }
    if (has(s, "const") && !equal(s.const, v)) err("expected " + JSON.stringify(s.const));
    if (s.enum && !s.enum.some((e: J) => equal(e, v))) err("expected one of " + s.enum.map((e: J) => JSON.stringify(e)).join(", "));

    if (typeof v === "string") {
      const n = [...v].length;
      if (s.minLength !== undefined && n < s.minLength) err("minimum length is " + s.minLength);
      if (s.maxLength !== undefined && n > s.maxLength) err("maximum length is " + s.maxLength);
      if (s.pattern && !new RegExp(s.pattern, "u").test(v)) err(JSON.stringify(v) + " does not match " + s.pattern);
    }
    if (typeof v === "number") {
      if (s.minimum !== undefined && v < s.minimum) err("must be >= " + s.minimum);
      if (s.maximum !== undefined && v > s.maximum) err("must be <= " + s.maximum);
      if (s.exclusiveMinimum !== undefined && v <= s.exclusiveMinimum) err("must be > " + s.exclusiveMinimum);
      if (s.exclusiveMaximum !== undefined && v >= s.exclusiveMaximum) err("must be < " + s.exclusiveMaximum);
      if (s.multipleOf !== undefined && v % s.multipleOf !== 0) err("must be a multiple of " + s.multipleOf);
    }
    if (Array.isArray(v)) {
      if (s.minItems !== undefined && v.length < s.minItems) err("minimum items: " + s.minItems);
      if (s.maxItems !== undefined && v.length > s.maxItems) err("maximum items: " + s.maxItems);
      if (s.uniqueItems && v.some((x, i) => v.slice(0, i).some((y) => equal(x, y)))) err("items must be unique");
      const prefix = s.prefixItems ?? [];
      v.forEach((x, i) => {
        if (i < prefix.length) sub(prefix[i], x, path + ptr(i));
        else if (s.items !== undefined) sub(s.items, x, path + ptr(i));
      });
    }
    if (isObj(v)) {
      const keys = Object.keys(v);
      for (const k of s.required ?? []) if (!has(v, k)) err('missing required property "' + k + '"');
      if (s.minProperties !== undefined && keys.length < s.minProperties) err("minimum properties: " + s.minProperties);
      if (s.maxProperties !== undefined && keys.length > s.maxProperties) err("maximum properties: " + s.maxProperties);
      for (const [k, deps] of Object.entries(s.dependentRequired ?? {}))
        if (has(v, k)) for (const d of deps as string[]) if (!has(v, d)) err('"' + k + '" requires "' + d + '"');
      for (const k of keys) {
        const p = path + ptr(k);
        if (s.propertyNames) sub(s.propertyNames, k, p);
        if (has(s.properties, k)) sub(s.properties[k], v[k], p);
        else if (s.additionalProperties === false) err('unknown property "' + k + '"');
        else if (s.additionalProperties !== undefined && s.additionalProperties !== true) sub(s.additionalProperties, v[k], p);
      }
    }
    for (const b of s.allOf ?? []) sub(b, v, path);
    if (s.anyOf) {
      const rs: Result[] = s.anyOf.map((b: J) => this.validate(b, v, file, path));
      const ok = rs.filter((r) => !r.errors.length);
      if (ok.length) out.uses.push(...ok[0].uses);
      else this.branchError(rs, v, path, out);
    }
    if (s.oneOf) {
      const rs: Result[] = s.oneOf.map((b: J) => this.validate(b, v, file, path));
      const ok = rs.filter((r) => !r.errors.length);
      if (ok.length === 1) out.uses.push(...ok[0].uses);
      else if (ok.length > 1) err("matches more than one allowed form");
      else this.branchError(rs, v, path, out);
    }
    if (s.not && !this.validate(s.not, v, file, path).errors.length) err("matches a forbidden form");
    if (s.if) {
      const cond = !this.validate(s.if, v, file, path).errors.length;
      const b = cond ? s.then : s.else;
      if (b !== undefined) sub(b, v, path);
    }

    if (s["x-grid"]) out.uses.push({ kind: "grid", mode: s["x-grid"], value: v, path });
    if (s["x-tokenType"] && isObj(v) && typeof v.$token === "string")
      out.uses.push({ kind: "type", type: s["x-tokenType"], name: v.$token, path });
    if (s["x-icon"] && typeof v === "string") out.uses.push({ kind: "icon", name: v, path, allowFile: s["x-icon"] === "registry-or-file" });
    if (s["x-touch"] === "mobile") out.uses.push({ kind: "touch", value: v, path });
    return out;
  }

  branchError(rs: Result[], v: J, path: string, out: Result) {
    // Prefer the branch whose errors go deepest, which is usually the intended one.
    const score = (r: Result) => {
      const mismatch = r.errors.some((e) => e.path === path &&
        (/^expected (object|array|string|integer|number|boolean|null)/.test(e.message) ||
         e.message.startsWith("missing required property") ||
         e.message.startsWith("expected \"")));
      const depth = Math.max(0, ...r.errors.map((e) => e.path.length - path.length));
      return (mismatch ? -1000 : 0) + depth - r.errors.length * 2;
    };
    const best = [...rs].sort((a, b) => score(b) - score(a))[0];
    if (isObj(v) && best && score(best) >= -4) out.errors.push(...best.errors);
    else out.errors.push({ path, message: "value " + JSON.stringify(v) + " does not match any allowed form" });
  }
}

function walkFiles(dir: string, base = ""): string[] {
  if (!existsSync(dir)) return [];
  const out: string[] = [];
  for (const e of readdirSync(dir, { withFileTypes: true })) {
    const rel = base ? base + "/" + e.name : e.name;
    if (e.isDirectory()) out.push(...walkFiles(join(dir, e.name), rel));
    else out.push(rel);
  }
  return out.sort();
}

function matcher(pattern: string): RegExp {
  const esc = pattern.replace(/[.+^$()|[\]\\]/g, "\\$&");
  return new RegExp("^" + esc.replace(/\*/g, "[^/]+").replace(/\{en,ru\}/g, "(?:en|ru)") + "$");
}

const skins = ["sky", "minimal", "grafite"] as const;
const modes = ["light", "dark"] as const;
type SkinData = Record<string, Record<string, Map<string, string>>>;

export function readSkins(root: string): SkinData {
  const result: SkinData = {};
  for (const skin of skins) {
    const css = readFileSync(join(root, "packages/tokens/skins", skin + ".css"), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
    const light = new Map<string, string>();
    const dark = new Map<string, string>();
    for (const m of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
      const prelude = m[1].trim();
      const isDark = prelude.includes('[data-skin="' + skin + '"]:is(.dark');
      const isLight = prelude.split(",").map((x) => x.trim()).includes('[data-skin="' + skin + '"]');
      if (!isDark && !isLight) continue;
      for (const d of m[2].matchAll(/(--[A-Za-z0-9_-]+)\s*:\s*([^;]+);?/g))
        (isDark ? dark : light).set(d[1], d[2].trim());
    }
    result[skin] = { light, dark: new Map([...light, ...dark]) };
  }
  return result;
}

function skinHas(map: Map<string, string>, name: string, seen = new Set<string>()): boolean {
  const v = map.get(name);
  if (v === undefined || v === "" || seen.has(name)) return false;
  const next = new Set(seen).add(name);
  for (const m of v.matchAll(/var\(\s*(--[A-Za-z0-9_-]+)/g)) if (!skinHas(map, m[1], next)) return false;
  return true;
}

// Classify skin variables by their semantic name, following aliases for generic names.
function namedSkinType(name: string): string | undefined {
  if (/^--(?:tw-)?shadow(?:-|$)/.test(name)) return "shadow";
  if (/^--radius(?:-|$)/.test(name)) return "radius";
  if (/^--font-weight(?:-|$)/.test(name) || /^--tracking(?:-|$)/.test(name)) return "typography";
  if (/^--font(?:-|$)/.test(name)) return "font";
  if (/^--(?:spacing|space|gap|padding|margin)(?:-|$)/.test(name)) return "spacing";
  if (/^--(?:size|control-height|width|height|breakpoint)(?:-|$)/.test(name) || /^--control-(?:width|size)(?:-|$)/.test(name)) return "dimension";
  if (/^--color-/.test(name)) return "color";
  return undefined;
}

function isColor(v: string): boolean {
  return /^(?:#[0-9a-f]{3,8}|(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch|color|color-mix|light-dark)\(.*\)|transparent|currentcolor|black|white)$/i.test(v.trim());
}

function skinType(map: Map<string, string>, name: string, seen = new Set<string>()): string {
  if (seen.has(name)) return "unknown";
  const next = new Set(seen).add(name);
  const named = namedSkinType(name);
  const v = (map.get(name) ?? "").trim();
  const alias = /^var\(\s*(--[A-Za-z0-9_-]+)\s*\)$/.exec(v);
  if (alias) {
    const target = skinType(map, alias[1], next);
    if (named && target !== "unknown" && named !== target) return named + " aliasing " + target;
    return named ?? target;
  }
  const actual = isColor(v) ? "color"
    : /^(?:0|[+-]?(?:\d+(?:\.\d+)?|\.\d+)(?:px|rem|em|%|vw|vh))$/.test(v) ? "length"
    : undefined;
  if (named === "color") return actual === "color" ? "color" : (actual ?? "unknown");
  if (named === "radius" || named === "spacing" || named === "dimension")
    return actual === "length" || v.startsWith("calc(") ? named : (actual ?? "unknown");
  if (named === "shadow" || named === "font") {
    if (actual === "color") return "color";
    if (actual === "length") return "length";
    return named;
  }
  if (named) return named;
  if (actual) return actual;
  if (/(?:^|\s)(?:inset\s+)?-?\d+(?:\.\d+)?(?:px|rem)?\s+-?\d+(?:\.\d+)?(?:px|rem)?\s+/.test(v)) return "shadow";
  return "unknown";
}

function skinTypeMatches(expected: string, actual: string): boolean {
  if (expected === actual) return true;
  return (expected === "spacing" || expected === "dimension") && (actual === "spacing" || actual === "dimension");
}

function isDesignComponent(f: string): boolean {
  return /^design\/(?:components\/[^/]+|modules\/[^/]+\/[^/]+)\.json$/.test(f);
}

type Token = { type: string; values: J[] };
const paddingSides = ["block", "inline", "blockStart", "blockEnd", "inlineStart", "inlineEnd"];


type ModuleAssets = {
  name: string;
  dir: string;
  en: Record<string, string> | null;
  ru: Record<string, string> | null;
  icons: Set<string>;
  mergedEn?: Record<string, string>;
  mergedRu?: Record<string, string>;
  documents: [string, J, Use[]][];
};

function safeFile(base: string, relative: string): string | null {
  if (!relative || pathIsAbsolute(relative)) return null;
  const p = resolve(base, relative);
  const b = resolve(base);
  if (p !== b && !p.startsWith(b + sepPath)) return null;
  if (!existsSync(p)) return null;
  const realBase = realpathSync(b), real = realpathSync(p);
  if (real !== realBase && !real.startsWith(realBase + sepPath)) return null;
  return statSync(real).isFile() ? p : null;
}

// The repository root is found from the conventional location design/modules/<name>.
function repositoryRoot(moduleDir: string): string {
  const parent = dirname(moduleDir);
  if (basename(parent) === "modules" && basename(dirname(parent)) === "design") return dirname(dirname(parent));
  throw new Error(moduleDir + ": module directory must be <repository>/design/modules/<name>");
}

function loadModule(
  coreRoot: string, moduleDir: string, index: number,
  add: (file: string, path: string, message: string) => void,
  schemas: Schemas, manifestSchema: string,
): ModuleAssets | null {
  const repo = repositoryRoot(moduleDir);
  const manifestPath = join(moduleDir, "manifest.json");
  const shown = (p: string) => relative(process.cwd(), p).startsWith("..") ? p : relative(process.cwd(), p);
  const readJSON = (p: string): J => {
    try { return JSON.parse(readFileSync(p, "utf8")); }
    catch (e) { add(shown(p), "", existsSync(p) ? "invalid JSON: " + (e as Error).message : "file is missing"); return undefined; }
  };
  const manifest = readJSON(manifestPath);
  if (manifest === undefined) return null;
  const mr = schemas.validate(schemas.load(manifestSchema), manifest, manifestSchema);
  for (const e of mr.errors) add(shown(manifestPath), e.path, e.message);
  if (mr.errors.length) return null;
  const name: string = manifest.name;
  const prefix = "design/modules/" + name + "/";
  if (basename(moduleDir) !== name) add(shown(manifestPath), "/name", 'module name "' + name + '" does not match its directory');

  const mod: ModuleAssets = { name, dir: moduleDir, en: null, ru: null, icons: new Set(), documents: [] };
  const resolveAsset = (p: string, location: string, schemaFile: string | null): { file: string; data: J } | null => {
    if (!p.startsWith(prefix)) {
      add(shown(manifestPath), location, '"' + p + '" is outside ' + prefix);
      return null;
    }
    const full = safeFile(repo, p);
    if (!full) { add(shown(manifestPath), location, '"' + p + '" does not exist or is outside the repository'); return null; }
    const data = readJSON(full);
    if (data === undefined) return null;
    return { file: full, data };
  };

  const modLocales = manifest.i18n ? Object.keys(manifest.i18n).filter((l) => ["en", "ru"].includes(l)) : ["en", "ru"];
  if (manifest.i18n) {
    for (const loc of modLocales) {
      const a = resolveAsset(manifest.i18n[loc], "/i18n/" + loc, null);
      if (!a) continue;
      const f = resolve(coreRoot, "packages/specs/schema/i18n.schema.json");
      const r = schemas.validate(schemas.load(f), a.data, f);
      for (const e of r.errors) add(shown(a.file), e.path, e.message);
      if (!r.errors.length) mod[loc] = a.data;
    }
  }
  for (const loc of ["en", "ru"] as const) {
    const dict = mod[loc], other = mod[loc === "en" ? "ru" : "en"];
    if (dict && other) for (const k of Object.keys(dict)) {
      const file = join(repo, manifest.i18n[loc === "en" ? "ru" : "en"]);
      if (!has(other, k)) add(shown(file), ptr(k), 'missing translation for "' + k + '"');
      else if (loc === "en" && translationPlaceholders(dict[k]) !== translationPlaceholders(other[k]))
        add(shown(file), ptr(k), 'placeholders differ between en and ru for "' + k + '"');
    }
  }

  const readCore = (p: string): J => {
    try { return JSON.parse(readFileSync(join(coreRoot, "packages/specs", p), "utf8")); }
    catch { return null; }
  };
  for (const loc of modLocales) {
    const core = readCore("i18n/" + loc + ".json") ?? {};
    const own = mod[loc] ?? {};
    for (const k of Object.keys(own)) if (has(core, k))
      add(shown(join(repo, manifest.i18n[loc])), ptr(k), 'translation key "' + k + '" is already defined by core');
    if (loc === "en") mod.mergedEn = Object.assign(Object.create(null), core, own);
    else if (loc === "ru") mod.mergedRu = Object.assign(Object.create(null), core, own);
    else mod["merged_" + loc] = Object.assign(Object.create(null), core, own);
  }

  if (manifest.icons) {
    const a = resolveAsset(manifest.icons, "/icons", null);
    if (a) {
      const f = resolve(coreRoot, "packages/specs/schema/module-icons.schema.json");
      const r = schemas.validate(schemas.load(f), a.data, f);
      for (const e of r.errors) add(shown(a.file), e.path, e.message);
      if (!r.errors.length) {
        const coreIcons = readCore("icons.json")?.icons ?? {};
        for (const [icon, def] of Object.entries<J>(a.data.icons)) {
          if (has(coreIcons, icon)) add(shown(a.file), "/icons" + ptr(icon), 'icon "' + icon + '" is already defined by core');
          const p = def.file ? safeFile(moduleDir, def.file) : safeFile(join(coreRoot, "packages/icons"), def.source);
          if (!p) add(shown(a.file), "/icons" + ptr(icon), "icon file " + (def.file ?? def.source) + " does not exist");
          else mod.icons.add(icon);
        }
      }
    }
  }

  const ids = new Set<string>();
  const listed: string[] = manifest.screens ?? [];
  listed.forEach((p, i) => {
    const a = resolveAsset(p, "/screens/" + i, null);
    if (!a) return;
    const f = resolve(coreRoot, "packages/specs/schema/screen.schema.json");
    const r = schemas.validate(schemas.load(f), a.data, f);
    for (const e of r.errors) add(shown(a.file), e.path, e.message);
    if (r.errors.length) return;
    if (ids.has(a.data.id)) add(shown(a.file), "/id", 'duplicate id "' + a.data.id + '"');
    ids.add(a.data.id);
    moduleDisplay.set(moduleKey(index, p), shown(a.file));
    mod.documents.push([moduleKey(index, p), a.data, r.uses]);
  });

  // Catch screens that exist in the module but were omitted from its manifest.
  for (const f of walkFiles(moduleDir)) {
    if (!f.endsWith(".json") || f === "manifest.json") continue;
    const repoPath = prefix + f;
    if (listed.includes(repoPath)) continue;
    let d: J;
    try { d = JSON.parse(readFileSync(join(moduleDir, f), "utf8")); } catch { continue; }
    if (isObj(d) && d.kind === "screen")
      add(shown(join(moduleDir, f)), "", "screen is not listed in the module manifest");
  }
  return mod;
}

const moduleDisplay = new Map<string, string>();
const moduleKey = (index: number, p: string) => "@module-" + index + "/" + p;
const translationPlaceholders = (s: string) => [...new Set([...s.matchAll(/\{([A-Za-z0-9_]+)\}/g)].map((m) => m[1]))].sort().join(",");

export function validateSpecs(root: string, moduleDirs: string[] = []): { errors: Issue[]; files: number } {
  const dir = join(root, "packages/specs");
  const errors: Issue[] = [];
  const add = (file: string, path: string, message: string) =>
    errors.push({ file: moduleDisplay.get(file) ?? "packages/specs/" + file, path, message });
  const schemas = new Schemas(dir);
  const rootSchema = schemas.load("spec.schema.json");
  const mapping: [RegExp, string][] = Object.entries(rootSchema["x-files"] as Record<string, string>)
    .map(([p, f]) => [matcher(p), resolve(dir, f)]);

  const docs = new Map<string, J>();
  const uses = new Map<string, Use[]>();
  const required = [
    "design/tokens.json", "design/density.json", "design/typography.json",
    "fields.json", "icons.json", "i18n/en.json", "i18n/ru.json",
  ];
  for (const f of required) if (!existsSync(join(dir, f))) add(f, "", "required file is missing");

  let count = 0;
  for (const f of walkFiles(dir)) {
    if (f === "README.md" || f === "package.json" || f === "spec.schema.json" || basename(f) === ".gitkeep") continue;
    if (f.startsWith("validator/")) continue; // the validator and its tests are tooling, not specifications
    if (f.startsWith("schema/")) { schemas.load(resolve(dir, f)); continue; }
    const m = mapping.find(([re]) => re.test(f));
    if (!m) { add(f, "", "unknown spec file; no schema is mapped to this path"); continue; }
    count++;
    let data: J;
    try { data = JSON.parse(readFileSync(join(dir, f), "utf8")); }
    catch (e) { add(f, "", "invalid JSON: " + (e as Error).message); continue; }
    const r = schemas.validate(schemas.load(m[1]), data, m[1]);
    for (const e of r.errors) add(f, e.path, e.message);
    if (!r.errors.length) { docs.set(f, data); uses.set(f, r.uses); }
  }


  // Module directories may live in another repository. Each module is validated against core plus its own assets.
  const moduleOf = new Map<string, ModuleAssets>();
  const modules: ModuleAssets[] = [];
  const checkedManifest = resolve(dir, "schema/module-manifest.schema.json");
  for (const [index, moduleDir] of moduleDirs.entries()) {
    const mod = loadModule(root, resolve(moduleDir), index, (rel: string, path: string, message: string) => {
      errors.push({ file: rel, path, message });
    }, schemas, checkedManifest);
    if (!mod) continue;
    modules.push(mod);
  }

  for (const mod of modules) {
    for (const [f, d, u] of mod.documents) {
      docs.set(f, d);
      uses.set(f, u);
      moduleOf.set(f, mod);
      count++;
    }
  }

  const skinData = readSkins(root);
  const tokens = new Map<string, Token>();

  const tokenDocs = docs.get("design/tokens.json");
  if (tokenDocs) for (const [name, t] of Object.entries<J>(tokenDocs.tokens)) {
    const p = "/tokens" + ptr(name);
    const values: J[] = [t.value];
    const reported = new Set<string>();
    for (const skin of skins) for (const mode of modes) {
      const o = t.overrides?.[skin]?.[mode];
      if (o && !values.includes(o)) values.push(o);
      for (const src of [t.value, o]) if (isObj(src) && src.$skin) {
        const key = skin + "/" + mode + "/" + src.$skin;
        if (!reported.has(key) && !skinHas(skinData[skin][mode], src.$skin)) {
          reported.add(key);
          add("design/tokens.json", p, "skin token " + src.$skin + " is missing or unresolved in " + skin + "/" + mode);
        } else if (skinHas(skinData[skin][mode], src.$skin)) {
          const actual = skinType(skinData[skin][mode], src.$skin);
          const typeKey = key + "/type";
          if (!skinTypeMatches(t.type, actual) && !reported.has(typeKey)) {
            reported.add(typeKey);
            add("design/tokens.json", p, "token type " + t.type + " does not match skin token " + src.$skin + " (" + actual + ") in " + skin + "/" + mode);
          }
        }
      }
    }
    if (typeof t.value === "number") {
      if (t.type !== "spacing" && t.type !== "dimension")
        add("design/tokens.json", p, t.type + ' token must reference packages/tokens through {"$skin": "--name"}');
      else if (t.type === "spacing" && t.value % 4 !== 0)
        add("design/tokens.json", p, "spacing " + t.value + " is not a multiple of 4");
      else if (t.type === "dimension" && t.value % 8 !== 0)
        add("design/tokens.json", p, "dimension " + t.value + " is not a multiple of 8");
    }
    const prefixTypes: Record<string, string> = { color: "color", radius: "radius", shadow: "shadow", font: "font", space: "spacing", spacing: "spacing" };
    const prefixType = prefixTypes[name.split(".")[0]];
    if (prefixType && t.type !== prefixType)
      add("design/tokens.json", p, 'token "' + name + '" must have type ' + prefixType + ", got " + t.type);
    if (name.startsWith("density.") || name.startsWith("typography."))
      add("design/tokens.json", p, 'token "' + name + '" uses a reserved prefix (density. or typography.)');
    tokens.set(name, { type: t.type, values });
  }

  const density = docs.get("design/density.json");
  if (density) {
    const names = new Set<string>();
    for (const d of Object.values<J>(density.densities)) for (const k of Object.keys(d)) names.add(k);
    for (const k of names) {
      const values: J[] = [];
      for (const d of ["comfortable", "compact"]) {
        if (has(density.densities[d], k)) values.push(density.densities[d][k]);
        else add("design/density.json", "/densities/" + d, 'missing "' + k + '"; both densities must declare the same tokens');
      }
      tokens.set("density." + k, { type: /Padding$/.test(k) ? "spacing" : "dimension", values });
    }
  }
  const typography = docs.get("design/typography.json");
  if (typography) {
    for (const [k, v] of Object.entries<J>(typography.styles))
      tokens.set("typography." + k, { type: "typography", values: [v] });
    for (const [k, v] of Object.entries<J>(typography.mobile ?? {})) {
      if (tokens.has("typography.mobile." + k)) add("design/typography.json", "/mobile" + ptr(k), "duplicate typography token");
      tokens.set("typography.mobile." + k, { type: "typography", values: [v] });
    }
    if (!has(typography.styles, typography.default))
      add("design/typography.json", "/default", 'unknown typography style "' + typography.default + '"');
  }

  function leaves(v: J, seen: string[] = []): { values: J[]; cycle: boolean } {
    const out = { values: [] as J[], cycle: false };
    const merge = (x: J, next = seen) => {
      const r = leaves(x, next);
      out.values.push(...r.values);
      out.cycle ||= r.cycle;
    };
    if (isObj(v) && typeof v.$token === "string") {
      const n = v.$token;
      if (seen.includes(n)) { out.cycle = true; return out; }
      for (const x of tokens.get(n)?.values ?? []) merge(x, [...seen, n]);
    } else if (isObj(v) && Object.keys(v).length > 0 && Object.keys(v).every((k) => paddingSides.includes(k))) {
      for (const x of Object.values(v)) merge(x);
    } else out.values.push(v);
    return out;
  }

  const en = docs.get("i18n/en.json");
  const ru = docs.get("i18n/ru.json");
  const placeholders = (s: string) => [...new Set([...s.matchAll(/\{([A-Za-z0-9_]+)\}/g)].map((m) => m[1]))].sort().join(",");
  if (en && ru) {
    for (const k of Object.keys(en)) {
      if (!has(ru, k)) add("i18n/ru.json", ptr(k), 'missing translation for "' + k + '"');
      else if (placeholders(en[k]) !== placeholders(ru[k]))
        add("i18n/ru.json", ptr(k), 'placeholders differ between en and ru for "' + k + '"');
    }
    for (const k of Object.keys(ru)) if (!has(en, k)) add("i18n/en.json", ptr(k), 'missing translation for "' + k + '"');
  }

  const iconsFile = docs.get("icons.json");
  const iconNames = new Set<string>();
  if (iconsFile) {
    for (const [name, icon] of Object.entries<J>(iconsFile.icons)) {
      iconNames.add(name);
      const p = join(root, "packages/icons", icon.source);
      if (!existsSync(p) || !statSync(p).isFile())
        add("icons.json", "/icons" + ptr(name) + "/source", "icon file packages/icons/" + icon.source + " does not exist");
    }
    if (!iconNames.has(iconsFile.fallback)) add("icons.json", "/fallback", 'unknown fallback icon "' + iconsFile.fallback + '"');
  }

  const primitives = new Set<string>();
  const barrel = join(root, "packages/ui/ui/index.svelte.ts");
  if (existsSync(barrel))
    for (const m of readFileSync(barrel, "utf8").matchAll(/export\s*\{\s*default\s+as\s+(\w+)\s*\}/g)) primitives.add(m[1]);

  const designs = new Map<string, J>();
  const designByName = new Map<string, J>();
  const components = new Map<string, J>();
  const groups: Record<string, Map<string, J>> = { screens: new Map(), layouts: new Map(), fixtures: new Map() };

  for (const [f, d] of docs) {
    const folder = f.includes("/") ? f.slice(0, f.lastIndexOf("/")) : "";
    if (isDesignComponent(f)) {
      const id = basename(f, ".json");
      if (designs.has(id)) add(f, "", 'duplicate design component file name "' + id + '"');
      designs.set(id, d);
      if (designByName.has(d.name)) add(f, "/name", 'duplicate design component "' + d.name + '"');
      designByName.set(d.name, d);
      for (const group of ["variants", "sizes"]) for (const [n, v] of Object.entries<J>(d[group] ?? {}))
        for (const part of Object.keys(v)) if (!has(d.parts, part))
          add(f, "/" + group + ptr(n) + ptr(part), 'unknown part "' + part + '"');
      if (d.defaultVariant && !has(d.variants, d.defaultVariant))
        add(f, "/defaultVariant", 'unknown variant "' + d.defaultVariant + '"');
      if (!primitives.has(d.primitive)) add(f, "/primitive", 'unknown UI8Kit primitive "' + d.primitive + '"');
    } else if (folder === "components") {
      if (components.has(d.name) || primitives.has(d.name)) add(f, "/name", 'duplicate component name "' + d.name + '"');
      components.set(d.name, d);
    } else if (groups[folder]) {
      if (groups[folder].has(d.id)) add(f, "/id", 'duplicate id "' + d.id + '"');
      groups[folder].set(d.id, d);
    }
  }

  // Mobile-first: base, density and state values apply on mobile.
  // Responsive sm and above may use a smaller desktop hit area.
  for (const [f, d] of docs) if (isDesignComponent(f)) {
    const visit = (v: J, path: string) => {
      if (!isObj(v)) return;
      for (const [k, x] of Object.entries(v)) {
        const p = path + ptr(k);
        if (k === "touchTargetHeight") {
          const desktop = /\/(?:responsive\/(?:sm|md|lg|xl|2xl)|media\/fine)$/.test(path);
          if (!desktop) uses.get(f)?.push({ kind: "touch", value: x, path: p });
        } else visit(x, p);
      }
    };
    visit(d.parts, "/parts");
    visit(d.variants, "/variants");
    visit(d.sizes, "/sizes");
    for (const [flag, def] of Object.entries<J>(d.flags ?? {})) visit(def.parts, "/flags" + ptr(flag) + "/parts");
  }

  for (const [f, d] of docs) {
    const mod = moduleOf.get(f);
    for (const u of uses.get(f) ?? []) {
      if (u.kind === "touch") {
        for (const leaf of leaves(u.value).values) if (typeof leaf === "number" && leaf < 48)
          add(f, u.path, "touchTargetHeight " + leaf + " is below the mobile minimum of 48");
      } else if (u.kind === "icon") {
        const fileIcon = u.allowFile && ["solid", "regular"].some((folder) => {
          const p = join(root, "packages/icons", folder, u.name + ".svg");
          return existsSync(p) && statSync(p).isFile();
        });
        if (iconsFile && !iconNames.has(u.name) && !mod?.icons.has(u.name) && !fileIcon)
          add(f, u.path, 'unknown icon "' + u.name + '"; declare it in packages/specs/icons.json');
      } else if (u.kind === "type") {
        const t = tokens.get(u.name);
        if (t && t.type !== u.type && !(u.type === "spacing" && t.type === "dimension"))
          add(f, u.path, 'token "' + u.name + '" is ' + t.type + ", expected " + u.type);
      } else {
        if (isObj(u.value) && typeof u.value.$token === "string") {
          const t = tokens.get(u.value.$token);
          if (t && t.type !== "spacing" && t.type !== "dimension")
            add(f, u.path, 'token "' + u.value.$token + '" is ' + t.type + ", expected spacing or dimension");
        }
        for (const leaf of leaves(u.value).values) if (typeof leaf === "number") {
          const valid = u.mode === "inner" ? leaf % 4 === 0
            : u.mode === "control-gap" || u.mode === "overlay-offset" ? leaf === 4 || leaf % 8 === 0
            : leaf % 8 === 0;
          if (!valid)
            add(f, u.path, u.mode === "inner"
              ? leaf + " violates the grid: inner control padding must be a multiple of 4"
              : leaf + " violates the grid: expected a multiple of 8; 4px steps are allowed only for inner control padding, and gap 4 only inside controls");
        }
      }
    }

    if (d.kind === "fixture") {
      const t = d.target;
      const pool = t.kind === "component" ? components : groups[t.kind === "screen" ? "screens" : "layouts"];
      if (!pool.has(t.id)) add(f, "/target", "unknown " + t.kind + ' "' + t.id + '"');
      continue;
    }
    if (f.startsWith("i18n/")) continue;

    if (d.kind === "tokens") for (const [name, t] of Object.entries<J>(d.tokens)) {
      if (isObj(t.value) && t.value.$token) {
        const target = tokens.get(t.value.$token);
        if (target && target.type !== t.type)
          add(f, "/tokens" + ptr(name), "alias type " + t.type + " differs from " + target.type);
      }
    }
    if (d.kind === "screen" && d.layout && !groups.layouts.has(d.layout))
      add(f, "/layout", 'unknown layout "' + d.layout + '"');

    const designFor = (v: J): J => v.design ? designs.get(v.design) : designByName.get(v.use);
    const checkInteraction = (v: J, design: J, path: string) => {
      if (isObj(v.focus)) {
        const componentName = isDesignComponent(f) ? d.name : (v.design ? design?.name : v.use);
        const role = v.aria?.role ?? design?.aria?.role;
        const primitives = [componentName, design?.primitive].map((x) => String(x ?? "").toLowerCase());
        if (!primitives.some((x) => x === "dialog" || x === "sheet") && role !== "dialog" && role !== "alertdialog")
          add(f, path + "/focus", "focus is only allowed on a dialog or sheet");
        for (const [field, target] of [["initial", v.focus.initial], ["restoreTo", v.focus.restoreTo]] as const) {
          if (isObj(target) && design && !has(design.parts, target.part))
            add(f, path + "/focus/" + field + "/part", 'unknown part "' + target.part + '"');
        }
      }
      if (v.currencyField !== undefined && v.format !== "money")
        add(f, path + "/currencyField", 'currencyField requires format "money"');
    };
    if (isDesignComponent(f)) for (const [flag, def] of Object.entries<J>(d.flags ?? {})) {
      for (const group of ["show", "hide", "parts"]) {
        const entries: [string, string][] = group === "parts"
          ? Object.keys(def.parts ?? {}).map((n) => [n, n])
          : (def[group] ?? []).map((n: string, i: number) => [n, String(i)]);
        for (const [part, key] of entries) if (!has(d.parts, part))
          add(f, "/flags" + ptr(flag) + ptr(group) + ptr(key), 'unknown part "' + part + '"');
      }
    }
    const scanParams = (v: J, path: string) => {
      // Parameter objects are arbitrary data; only their translations refer to shared catalogs.
      if (Array.isArray(v)) { v.forEach((x, i) => scanParams(x, path + ptr(i))); return; }
      if (!isObj(v)) return;
      if (typeof v.t === "string") for (const [loc, dict] of [["en", en && mod ? mod.mergedEn : en], ["ru", ru && mod ? mod.mergedRu : ru]] as const)
        if (dict && !has(dict, v.t)) add(f, path, 'unknown translation key "' + v.t + '" (' + loc + ")");
      for (const [k, x] of Object.entries(v)) scanParams(x, path + ptr(k));
    };
    const scan = (v: J, path: string) => {
      if (isObj(v)) {
        const designDoc = isDesignComponent(f);
        const key = path.split("/").filter(Boolean);
        const designLocation = designDoc && ((key.length === 3 && key[0] === "flags" && key[2] === "parts")
          || key.length === 0
          || (key.length === 2 && key[0] === "parts")
          || (key.length === 3 && (key[0] === "variants" || key[0] === "sizes")));
        const viewLocation = !designDoc && typeof v.use === "string" && (d.kind === "screen" || d.kind === "component" || d.kind === "layout");
        if (designLocation || viewLocation) {
          const design = designDoc ? d : (v.design ? designs.get(v.design) : designByName.get(v.use));
          const checkPart = (name: string, p: string) => {
            if (design && !has(design.parts, name)) add(f, p, 'unknown part "' + name + '"');
          };
          const declaredDesignActions = new Set<string>();
          if (designDoc) {
            const collect = (x: J) => {
              if (isObj(x?.bind?.actions)) for (const a of Object.values<J>(x.bind.actions)) declaredDesignActions.add(a.action);
            };
            collect(d);
            for (const x of Object.values<J>(d.parts ?? {})) collect(x);
            for (const group of ["variants", "sizes"]) for (const variant of Object.values<J>(d[group] ?? {}))
              for (const x of Object.values<J>(variant)) collect(x);
            for (const def of Object.values<J>(d.flags ?? {})) for (const x of Object.values<J>(def.parts ?? {})) collect(x);
          }
          const checkAction = (name: string, p: string) => {
            if (d.kind === "screen" && !has(d.actions, name)) add(f, p, 'unknown action "' + name + '"');
            else if (d.kind === "component" && !(d.events ?? []).includes(name)) add(f, p, 'unknown action "' + name + '"');
            else if (designDoc && !declaredDesignActions.has(name)) add(f, p, 'unknown action "' + name + '"; declare it in bind.actions');
          };
          checkInteraction(v, design, path);
          if (viewLocation && isObj(v.flags)) {
            const declared = (design ?? components.get(v.use))?.flags ?? {};
            for (const flag of Object.keys(v.flags)) if (!has(declared, flag))
              add(f, path + "/flags" + ptr(flag), 'unknown flag "' + flag + '" for ' + (design?.name ?? v.use));
          }
          if (isObj(v.keyboard)) for (const [k, entry] of Object.entries<J>(v.keyboard)) {
            const list = Array.isArray(entry) ? entry : [entry];
            list.forEach((a: J, i: number) => {
              const p = path + "/keyboard" + ptr(k) + (Array.isArray(entry) ? ptr(i) : "");
              if (typeof a === "string") {
                if (viewLocation) checkAction(a, p);
              } else if (isObj(a)) {
                if (typeof a.action === "string") checkAction(a.action, p + "/action");
                if (typeof a.target === "string") checkPart(a.target, p + "/target");
                if (typeof a.focus === "string") checkPart(a.focus, p + "/focus");
              }
            });
          }
          if (isObj(v.aria?.attributes)) for (const [k, a] of Object.entries<J>(v.aria.attributes)) {
            if (isObj(a) && Array.isArray(a.parts)) a.parts.forEach((name: string, i: number) =>
              checkPart(name, path + "/aria/attributes" + ptr(k) + "/parts" + ptr(i)));
          }
          if (isObj(v.bind)) for (const [k, b] of Object.entries<J>(v.bind)) {
            const p = path + "/bind" + ptr(k);
            if (k === "actions") {
              for (const [ev, a] of Object.entries<J>(b)) checkAction(a.action, p + ptr(ev) + "/action");
            } else if (isObj(b) && typeof b.source === "string" && d.kind === "screen" && !has(d.data, b.source)) {
              add(f, p + "/source", 'unknown data source "' + b.source + '"');
            }
          }
        }
      }
      if (isObj(v) && isDesignComponent(f) && isObj(v.noJs)) {
        const screen = v.noJs.fallback?.screen;
        if (typeof screen === "string" && !groups.screens.has(screen))
          add(f, path + "/noJs/fallback/screen", 'unknown fallback screen "' + screen + '"');
      }
      if (Array.isArray(v)) { v.forEach((x, i) => scan(x, path + ptr(i))); return; }
      if (!isObj(v)) return;
      if (typeof v.$token === "string") {
        if (!tokens.has(v.$token)) add(f, path, 'unknown token "' + v.$token + '"');
        else if (leaves(v).cycle) add(f, path, 'cyclic token reference "' + v.$token + '"');
      }
      if (typeof v.t === "string") {
        for (const [loc, dict] of [["en", en && mod ? mod.mergedEn : en], ["ru", ru && mod ? mod.mergedRu : ru]] as const)
          if (dict && !has(dict, v.t)) add(f, path, 'unknown translation key "' + v.t + '" (' + loc + ")");
      }
      if (typeof v.use === "string") {
        if (!primitives.has(v.use) && !components.has(v.use) && !designByName.has(v.use))
          add(f, path + "/use", 'unknown component "' + v.use + '"');
        let design = designByName.get(v.use);
        if (v.design) {
          design = designs.get(v.design);
          if (!design) add(f, path + "/design", 'unknown design component "' + v.design + '"');
        }
        if (v.variant && design && !has(design.variants, v.variant))
          add(f, path + "/variant", 'unknown variant "' + v.variant + '" for ' + design.name);
        if (v.size && design && !has(design.sizes, v.size))
          add(f, path + "/size", 'unknown size "' + v.size + '" for ' + design.name);
        if (v.on && (d.kind === "screen" || d.kind === "component")) for (const [ev, action] of Object.entries<string>(v.on)) {
          const allowed = d.kind === "screen" ? has(d.actions, action) : (d.events ?? []).includes(action);
          if (!allowed) add(f, path + "/on" + ptr(ev), 'unknown action "' + action + '"');
        }
        if (v.slots && components.has(v.use)) for (const slot of Object.keys(v.slots))
          if (!(components.get(v.use).slots ?? []).includes(slot))
            add(f, path + "/slots" + ptr(slot), 'unknown slot "' + slot + '" for ' + v.use);
      }
      if (typeof v.custom === "string") {
        if (typeof v.src !== "string" || !v.src.endsWith(".svelte")) {
          add(f, path + "/src", 'custom slot "' + v.custom + '" requires a .svelte src path');
        } else if (v.src.split("/").includes("..")) {
          add(f, path + "/src", 'custom slot "' + v.custom + '" src must not traverse outside root');
        }
        if (isObj(v.props)) scanParams(v.props, path + "/props");
      }
      if (typeof v.slot === "string" && (d.kind === "layout" || d.kind === "component"))
        if (!(d.slots ?? []).includes(v.slot)) add(f, path + "/slot", 'undeclared slot "' + v.slot + '"');
      for (const [k, x] of Object.entries(v)) {
        if (k === "params" && isObj(x)) scanParams(x, path + ptr(k));
        else if (k === "optimistic" && isObj(x)) {
          for (const [ok, ox] of Object.entries<J>(x)) {
            if (ok === "value") scanParams(ox, path + ptr(k) + ptr(ok));
            else scan(ox, path + ptr(k) + ptr(ok));
          }
        } else scan(x, path + ptr(k));
      }
    };
    scan(d, "");
  }

  // Composition cycles would make generation recurse forever.
  const deps = (v: J, out = new Set<string>()): Set<string> => {
    if (Array.isArray(v)) v.forEach((x) => deps(x, out));
    else if (isObj(v)) {
      if (typeof v.use === "string" && components.has(v.use)) out.add(v.use);
      Object.values(v).forEach((x) => deps(x, out));
    }
    return out;
  };
  for (const [f, d] of docs) if (f.startsWith("components/")) {
    const visit = (n: string, stack: string[]): boolean => {
      if (stack.includes(n)) return true;
      const c = components.get(n);
      return !!c && [...deps(c.view, new Set())].some((x) => visit(x, [...stack, n]));
    };
    if ([...deps(d.view, new Set())].some((x) => visit(x, [d.name])))
      add(f, "/view", "cyclic component composition involving " + d.name);
  }

  const seen = new Set<string>();
  return {
    errors: errors.filter((e) => {
      const k = JSON.stringify(e);
      if (seen.has(k)) return false;
      seen.add(k);
      return true;
    }),
    files: count,
  };
}

if (import.meta.main) {
  try {
    let root = resolve(import.meta.dir, "..", "..", "..");
    const moduleDirs: string[] = [];
    const args = process.argv.slice(2);
    for (let i = 0; i < args.length; i++) {
      const a = args[i];
      if (a === "--root" || a === "--module") {
        const value = args[++i];
        if (!value || value.startsWith("--")) throw new Error(a + " requires a directory");
        if (a === "--root") root = resolve(value);
        else moduleDirs.push(resolve(value));
      } else throw new Error("unknown argument " + a);
    }
    const { errors, files } = validateSpecs(root, moduleDirs);
    if (errors.length) {
      for (const e of errors) console.error(e.file + (e.path ? "#" + e.path : "") + ": " + e.message);
      console.error("FAIL: " + errors.length + " spec error(s).");
      process.exit(1);
    }
    console.log("OK: " + files + " spec files are valid.");
  } catch (e) {
    console.error("FAIL: " + (e as Error).message);
    process.exit(1);
  }
}
