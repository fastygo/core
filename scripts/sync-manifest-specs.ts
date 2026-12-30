// Bundles the screen schema and core catalogs for the Go manifestcheck command.
//   bun scripts/sync-manifest-specs.ts [--check]
import { existsSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { join, resolve } from "node:path";

const root = resolve(import.meta.dir, "..");
const specs = join(root, "packages/specs");
const read = (p: string) => JSON.parse(readFileSync(join(specs, p), "utf8"));
const list = (p: string) => existsSync(join(specs, p)) ? readdirSync(join(specs, p)).filter((f) => f.endsWith(".json")).sort() : [];

const screen = read("schema/screen.schema.json");
const all = read("spec.schema.json").$defs;
const defs: Record<string, any> = {};
function collect(v: any): void {
  if (Array.isArray(v)) { v.forEach(collect); return; }
  if (!v || typeof v !== "object") return;
  if (typeof v.$ref === "string") {
    const name = v.$ref.split("#/$defs/")[1];
    if (!name || !all[name]) throw new Error("unsupported screen reference " + v.$ref);
    v.$ref = "#/$defs/" + name;
    if (!defs[name]) {
      defs[name] = all[name];
      collect(all[name]);
    }
  }
  for (const x of Object.values(v)) collect(x);
}
collect(screen);
screen.$defs = Object.fromEntries(Object.keys(defs).sort().map((k) => [k, defs[k]]));

const designs: Record<string, any> = {};
const addDesign = (dir: string) => {
  for (const f of list(dir)) {
    const d = read(dir + "/" + f);
    if (d.kind !== "design-component") continue;
    designs[f.slice(0, -5)] = {
      name: d.name,
      primitive: d.primitive,
      parts: Object.keys(d.parts ?? {}),
      variants: Object.keys(d.variants ?? {}),
      sizes: Object.keys(d.sizes ?? {}),
      role: d.aria?.role ?? "",
      flags: Object.keys(d.flags ?? {}),
    };
  }
};
addDesign("design/components");
if (existsSync(join(specs, "design/modules")))
  for (const m of readdirSync(join(specs, "design/modules")).sort()) addDesign("design/modules/" + m);

const barrel = readFileSync(join(root, "packages/ui/ui/index.svelte.ts"), "utf8");
const primitives = [...barrel.matchAll(/export\s*{\s*default\s+as\s+(\w+)\s*}/g)].map((m) => m[1]).sort();
const components: Record<string, any> = {};
for (const f of list("components")) {
  const d = read("components/" + f);
  components[d.name] = { slots: d.slots ?? [], flags: Object.keys(d.flags ?? {}) };
}
const icons: Record<string, any> = read("icons.json").icons;
const iconFiles = ["solid", "regular"].flatMap((folder) =>
  readdirSync(join(root, "packages/icons", folder)).filter((f) => f.endsWith(".svg")).map((f) => folder + "/" + f)).sort();

const bundle = {
  screen,
  i18nSchema: read("schema/i18n.schema.json"),
  iconsSchema: read("schema/module-icons.schema.json"),
  en: read("i18n/en.json"),
  ru: read("i18n/ru.json"),
  icons: Object.keys(icons),
  iconFiles,
  primitives,
  components,
  designs,
  layouts: list("layouts").map((f) => read("layouts/" + f).id),
};
const out = JSON.stringify(bundle, null, 2) + String.fromCharCode(10);
const target = join(root, "manifest/screens.bundle.json");
if (process.argv.includes("--check")) {
  if (!existsSync(target) || readFileSync(target, "utf8") !== out) {
    console.error("manifest/screens.bundle.json is out of date; run bun scripts/sync-manifest-specs.ts");
    process.exit(1);
  }
  console.log("OK: manifest/screens.bundle.json matches the specifications.");
} else {
  writeFileSync(target, out);
}
