#!/usr/bin/env bun
// Cross-runtime fixture DOM comparison (#7).
//
//   bun scripts/fixture-dom.ts            render every packages/specs/fixtures/*.json tree in the Svelte 5
//                                         runtime (server-rendered generated primitives) and in the Go
//                                         html/template runtime (generated primitives) and compare the
//                                         normalized DOM; exit 1 on any difference
//   bun scripts/fixture-dom.ts --print    also print the normalized DOM of every fixture
//
// A fixture tree is a list of nodes: { "use": "<Primitive>", "as"?: tag, "text"?: string, "children"?: [...],
// <attribute>: string | boolean }. Both runtimes render the same generated UI8Kit primitives, so the
// normalized trees (attribute order, boolean attribute syntax and SSR markers removed) must be identical.
import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync, readdirSync, readFileSync, rmSync, statSync, writeFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { pathToFileURL } from "node:url";

const root = join(import.meta.dir, "..");
const fixturesDir = join(root, "packages", "specs", "fixtures");
const uiDir = join(root, "packages", "ui");
const work = join(root, "web", ".fixture-dom");
const htmlGen = join(root, "temp", "fixture-dom-htmltemplate");
const print = process.argv.includes("--print");

type Node = { use?: string; as?: string; text?: string; children?: Node[]; [k: string]: unknown };

// Primitive → [Svelte file, html/template render name]
const primitives: Record<string, [string, string]> = {
  Box: ["box/Box.svelte", "box"],
  Text: ["text/Text.svelte", "text"],
  Button: ["button/Button.svelte", "button"],
  Link: ["link/Link.svelte", "link"],
  Input: ["input/Input.svelte", "input"],
  Textarea: ["textarea/Textarea.svelte", "textarea"],
  Label: ["label/Label.svelte", "label"],
  Form: ["form/Form.svelte", "form"],
  Checkbox: ["checkbox/Checkbox.svelte", "checkbox"],
  Radio: ["radio/Radio.svelte", "radio"],
  Select: ["select/Select.svelte", "select"],
  SelectOption: ["select/SelectOption.svelte", "select_option"],
  Dialog: ["dialog/Dialog.svelte", "dialog"],
  Disclosure: ["disclosure/Disclosure.svelte", "disclosure"],
  Summary: ["disclosure/Summary.svelte", "summary"],
  Image: ["image/Image.svelte", "image"],
  Separator: ["separator/Separator.svelte", "separator"],
};

// Attributes that map to typed html/template props (PascalCase); everything else goes to Attrs.
const typed: Record<string, string> = {
  class: "Class", id: "ID", name: "Name", value: "Value", type: "Type", href: "Href", action: "Action",
  method: "Method", for: "For", open: "Open", disabled: "Disabled", checked: "Checked", required: "Required",
  selected: "Selected", readonly: "ReadOnly", placeholder: "Placeholder", src: "Src", alt: "Alt",
  "aria-label": "AriaLabel", "aria-current": "AriaCurrent",
};
const svelteNames: Record<string, string> = { readonly: "readOnly", class: "class" };

const supportedCache = new Map<string, Set<string>>();
function supported(renderName: string, prop: string): boolean {
  if (!supportedCache.has(renderName)) {
    const dir = renderName.startsWith("select_") ? "select" : renderName;
    const files = readdirSync(join(htmlGen, "htmltemplate/ui", dir)).filter((f) => f.endsWith(".html"));
    const set = new Set<string>();
    for (const f of files) {
      const m = /Data: \w+ — ([^*]*)/.exec(readFileSync(join(htmlGen, "htmltemplate/ui", dir, f), "utf8"));
      for (const part of (m?.[1] ?? "").split(",")) {
        const name = part.trim().split(" ")[0];
        if (name) set.add(name);
      }
    }
    supportedCache.set(renderName, set);
  }
  return supportedCache.get(renderName)!.has(prop);
}

function fixtures(): { file: string; id: string; tree: Node }[] {
  return readdirSync(fixturesDir).filter((f) => f.endsWith(".json")).sort().map((f) => {
    const d = JSON.parse(readFileSync(join(fixturesDir, f), "utf8"));
    if (!d.data?.tree) throw new Error(`fixtures/${f}: data.tree is required for the DOM comparison`);
    return { file: f, id: d.id, tree: d.data.tree as Node };
  });
}

// ---------- normalization (parse5) ----------
const parse5Path = [
  join(root, "node_modules/.bun/parse5@7.3.0/node_modules/parse5/dist/index.js"),
  join(root, "tools/codegen/node_modules/parse5/dist/index.js"),
].find((p) => existsSync(p));
if (!parse5Path) throw new Error("parse5 not found; run bun install");
const { parseFragment } = (await import(pathToFileURL(parse5Path).href)) as any;
type N = { tag: string; attrs: Record<string, string>; children: (N | string)[] };
function normalize(html: string): (N | string)[] {
  const walk = (node: any): (N | string)[] => {
    const out: (N | string)[] = [];
    for (const c of node.childNodes ?? []) {
      if (c.nodeName === "#text") {
        const t: string = c.value ?? "";
        if (t.trim() !== "") out.push(t);
      } else if (c.nodeName === "#comment") {
        continue;
      } else if (c.tagName) {
        const attrs: Record<string, string> = {};
        for (const a of c.attrs ?? []) {
          if ((a.name === "onload" || a.name === "onerror") && a.value === "this.__e=event") continue;
          attrs[a.name] = a.value;
        }
        if (attrs.class !== undefined) attrs.class = [...new Set(attrs.class.split(/\s+/).filter(Boolean))].sort().join(" ");
        out.push({ tag: c.tagName, attrs, children: walk(c) });
      }
    }
    return out;
  };
  return walk(parseFragment(html));
}
function canon(v: unknown): string {
  return JSON.stringify(v, (_k, x) => (x && typeof x === "object" && !Array.isArray(x) ? Object.fromEntries(Object.entries(x).sort(([a], [b]) => a.localeCompare(b))) : x));
}
function diff(a: unknown, b: unknown, path = ""): string | null {
  if (canon(a) === canon(b)) return null;
  if (Array.isArray(a) && Array.isArray(b)) {
    const n = Math.max(a.length, b.length);
    for (let i = 0; i < n; i++) {
      const d = diff(a[i], b[i], `${path}/${i}`);
      if (d) return d;
    }
  }
  if (a && b && typeof a === "object" && typeof b === "object" && !Array.isArray(a) && !Array.isArray(b)) {
    for (const k of new Set([...Object.keys(a), ...Object.keys(b)])) {
      const d = diff((a as any)[k], (b as any)[k], `${path}/${k}`);
      if (d) return d;
    }
    if ((a as any).tag !== (b as any).tag) return `${path}: <${(a as any).tag}> vs <${(b as any).tag}>`;
  }
  return `${path}: svelte=${JSON.stringify(a)} htmltemplate=${JSON.stringify(b)}`;
}

// ---------- Svelte runtime ----------
async function renderSvelte(list: { id: string; tree: Node }[]): Promise<Record<string, string>> {
  const { compile } = await import(pathToFileURL(join(root, "web/node_modules/svelte/compiler")).href + "/index.js").catch(() => import(pathToFileURL(join(root, "web/node_modules/svelte/src/compiler/index.js")).href));
  const { render } = await import(pathToFileURL(join(root, "web/node_modules/svelte/src/server/index.js")).href);
  rmSync(work, { recursive: true, force: true });
  const outUi = join(work, "ui");
  const walkDir = (d: string) => {
    for (const e of readdirSync(d)) {
      const p = join(d, e);
      if (statSync(p).isDirectory()) walkDir(p);
      else if (p.endsWith(".svelte")) {
        const c = compile(readFileSync(p, "utf8"), { generate: "server", filename: p });
        const dest = join(outUi, relative(uiDir, p)) + ".js";
        mkdirSync(dirname(dest), { recursive: true });
        writeFileSync(dest, c.js.code.replace(/from (["'])(\.[^"']+)\.svelte\1/g, "from $1$2.svelte.js"));
      } else if (p.endsWith(".ts")) {
        const dest = join(outUi, relative(uiDir, p));
        mkdirSync(dirname(dest), { recursive: true });
        writeFileSync(dest, readFileSync(p));
      }
    }
  };
  walkDir(uiDir);

  const used = new Set<string>();
  const collect = (n: Node) => { if (n.use) used.add(n.use); for (const c of n.children ?? []) collect(c); };
  for (const f of list) collect(f.tree);

  const esc = (s: string) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/\{/g, "&#123;").replace(/\}/g, "&#125;");
  const attr = (k: string, v: unknown) => {
    const name = svelteNames[k] ?? k;
    if (typeof v === "boolean") return ` ${name}={${v}}`;
    return ` ${name}=${JSON.stringify(String(v))}`;
  };
  const emit = (n: Node): string => {
    if (!n.use) return esc(n.text ?? "");
    const p = primitives[n.use];
    if (!p) throw new Error(`unknown primitive ${n.use}`);
    let attrs = "";
    if (n.as) attrs += ` tag=${JSON.stringify(n.as)}`;
    for (const [k, v] of Object.entries(n)) {
      if (["use", "as", "text", "children"].includes(k)) continue;
      attrs += attr(k, v);
    }
    const inner = (n.text !== undefined ? esc(n.text) : "") + (n.children ?? []).map(emit).join("");
    return `<${n.use}${attrs}>${inner}</${n.use}>`;
  };

  const result: Record<string, string> = {};
  for (const f of list) {
    const imports = [...used].filter((u) => primitives[u]).map((u) => `import ${u} from "../ui/ui/${primitives[u][0]}.js";`).join("\n");
    const src = `<script>\n${imports}\n</script>\n${emit(f.tree)}\n`;
    const c = compile(src, { generate: "server", filename: `${f.id}.svelte` });
    const dest = join(work, "fixtures", `${f.id}.js`);
    mkdirSync(dirname(dest), { recursive: true });
    writeFileSync(dest, c.js.code);
    const mod = await import(pathToFileURL(dest).href);
    result[f.id] = render(mod.default).body;
  }
  return result;
}

// ---------- Go html/template runtime ----------
function renderHtmlTemplate(list: { id: string; tree: Node }[]): Record<string, string> {
  rmSync(htmlGen, { recursive: true, force: true });
  execFileSync("bun", ["src/infrastructure/cli.ts", "generate", "--out", htmlGen, "--runtimes", "htmltemplate"], { cwd: join(root, "tools/codegen"), stdio: "ignore" });
  const gen = join(htmlGen, "htmltemplate");
  const requests: { name: string; props: Record<string, unknown>; children?: string }[] = [];
  const escapeHtml = (s: string) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;").replace(/"/g, "&#34;");
  // Render children first (depth-first), then the node itself, by evaluating recursively in JS through
  // batches: collect a post-order list where each node records the indexes of its children.
  type Req = { name: string; props: Record<string, unknown>; parts: ({ text: string } | { ref: number })[] };
  const reqs: Req[] = [];
  const build = (n: Node): { text: string } | { ref: number } => {
    if (!n.use) return { text: escapeHtml(n.text ?? "") };
    const p = primitives[n.use];
    if (!p) throw new Error(`unknown primitive ${n.use}`);
    const props: Record<string, unknown> = {};
    const attrs: Record<string, unknown> = {};
    if (n.as) props.Tag = n.as;
    for (const [k, v] of Object.entries(n)) {
      if (["use", "as", "text", "children"].includes(k)) continue;
      if (typed[k] && supported(p[1], typed[k])) props[typed[k]] = v;
      else attrs[k] = v;
    }
    if (Object.keys(attrs).length) props.Attrs = attrs;
    const parts: Req["parts"] = [];
    if (n.text !== undefined) parts.push({ text: escapeHtml(n.text) });
    for (const c of n.children ?? []) parts.push(build(c));
    reqs.push({ name: p[1], props, parts });
    return { ref: reqs.length - 1 };
  };
  const roots = list.map((f) => build(f.tree));
  // Resolve in order: reqs is post-order, so children always have lower indexes.
  const rendered: string[] = [];
  const payload = reqs.map((q) => ({ q }));
  void payload; void requests;
  const outputs: string[] = [];
  for (let i = 0; i < reqs.length; i++) {
    const q = reqs[i];
    const children = q.parts.map((p) => ("text" in p ? p.text : outputs[(p as any).ref])).join("");
    const [html] = JSON.parse(execFileSync("go", ["run", "./cmd/parity"], {
      cwd: gen, input: JSON.stringify([{ name: q.name, props: q.props, children }]), encoding: "utf8", maxBuffer: 64 << 20,
    })) as string[];
    outputs.push(html);
  }
  void rendered;
  const result: Record<string, string> = {};
  list.forEach((f, i) => {
    const r = roots[i];
    result[f.id] = "text" in r ? r.text : outputs[(r as any).ref];
  });
  rmSync(htmlGen, { recursive: true, force: true });
  return result;
}

const list = fixtures();
if (list.length === 0) {
  console.error("no fixtures in packages/specs/fixtures");
  process.exit(1);
}
const svelte = await renderSvelte(list);
const html = renderHtmlTemplate(list);
let failures = 0;
for (const f of list) {
  const a = normalize(svelte[f.id]);
  const b = normalize(html[f.id]);
  const d = diff(a, b);
  if (print) console.log(`--- ${f.id}\n${JSON.stringify(a)}`);
  if (d) {
    failures++;
    console.error(`FAIL ${f.id}: ${d}`);
    console.error(`  svelte:       ${svelte[f.id]}`);
    console.error(`  htmltemplate: ${html[f.id]}`);
  } else {
    console.log(`ok  ${f.id.padEnd(14)} ${JSON.stringify(a).length} normalized chars identical in svelte and html/template`);
  }
}
rmSync(work, { recursive: true, force: true });
if (failures) {
  console.error(`FAIL: ${failures} of ${list.length} fixtures differ between runtimes`);
  process.exit(1);
}
console.log(`OK: ${list.length} fixtures render identical DOM in the Svelte and html/template runtimes.`);
